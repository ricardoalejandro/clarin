package whatsappcloud

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	baseURL   string
	version   string
	appID     string
	appSecret string
	http      *http.Client
}

func NewClient(baseURL, version, appID, appSecret string, httpClient *http.Client) *Client {
	client := http.Client{Timeout: 20 * time.Second}
	if httpClient != nil {
		client = *httpClient
	}
	// A caller may supply a shared client for timeouts or transport. Never
	// follow provider redirects or replay a POST through its redirect policy.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Jar = nil
	return &Client{
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		version:   strings.Trim(strings.TrimSpace(version), "/"),
		appID:     strings.TrimSpace(appID),
		appSecret: strings.TrimSpace(appSecret),
		http:      &client,
	}
}

type GraphError struct {
	HTTPStatus  int
	Message     string
	Type        string
	Code        int
	Subcode     int
	TraceID     string
	IsTransient bool
}

func (e *GraphError) Error() string {
	if e == nil {
		return "Meta Graph API error"
	}
	// Graph messages can echo recipient details, content or credentials.
	if e.Code != 0 {
		return fmt.Sprintf("Meta Graph API error (code %d)", e.Code)
	}
	return fmt.Sprintf("Meta Graph API error (HTTP %d)", e.HTTPStatus)
}

// IsDefinitiveRejection reports an explicit, non-transient rejection. A false
// result is never proof that a send can be safely repeated. Meta also returns
// throttling and service failures as HTTP 400, so allow only documented codes.
// https://developers.facebook.com/documentation/business-messaging/whatsapp/support/error-codes
func IsDefinitiveRejection(err error) bool {
	var graph *GraphError
	if !errors.As(err, &graph) || graph == nil || graph.IsTransient || errors.Is(err, ErrSendOutcomeUnknown) {
		return false
	}
	switch graph.HTTPStatus {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
	default:
		return false
	}
	switch graph.Code {
	case 3, 10, 33, 100, 190, 368, 130403, 130497, 131005, 131031, 131042, 131045, 133010: // authorization, account, request
		return true
	case 131008, 131009, 131021, 131026, 131030, 131047, 131050, 131051, 131062, 131063: // recipient or message
		return true
	case 132000, 132001, 132005, 132007, 132012, 132015, 132016, 132018: // template
		return true
	default:
		return graph.Code >= 200 && graph.Code <= 299 // Graph permission errors
	}
}

type OAuthToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

type PhoneNumber struct {
	ID                     string `json:"id"`
	DisplayPhoneNumber     string `json:"display_phone_number"`
	VerifiedName           string `json:"verified_name"`
	QualityRating          string `json:"quality_rating"`
	CodeVerificationStatus string `json:"code_verification_status"`
	IsOnBizApp             bool   `json:"is_on_biz_app"`
	PlatformType           string `json:"platform_type"`
}

type Template struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Status         string          `json:"status"`
	Category       string          `json:"category"`
	Language       string          `json:"language"`
	Components     json.RawMessage `json:"components"`
	RejectedReason string          `json:"rejected_reason"`
}

type SendRequest struct {
	// To is either an international phone number or a complete business-scoped ID.
	To       string
	Text     string
	Template *TemplateMessage
	Reaction *ReactionMessage
	Media    *OutboundMedia
}

type ReactionMessage struct {
	MessageID string `json:"message_id"`
	Emoji     string `json:"emoji"`
}

type TemplateMessage struct {
	Name       string          `json:"name"`
	Language   string          `json:"language"`
	Components json.RawMessage `json:"components,omitempty"`
}

type SendResult struct {
	MessageID string
	WAID      string
}

var ErrSendOutcomeUnknown = errors.New("Meta send outcome is unknown")

func (c *Client) ExchangeCode(ctx context.Context, code string) (*OAuthToken, error) {
	if c.appID == "" || c.appSecret == "" {
		return nil, errors.New("Meta App ID/App Secret are not configured")
	}
	values := url.Values{}
	values.Set("client_id", c.appID)
	values.Set("client_secret", c.appSecret)
	values.Set("code", strings.TrimSpace(code))
	endpoint := c.baseURL + "/" + c.version + "/oauth/access_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, errors.New("could not create Meta OAuth request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("Meta OAuth service is unavailable")
	}
	defer resp.Body.Close()
	var result OAuthToken
	if err := decodeGraphResponse(resp, &result); err != nil {
		return nil, redactGraphError(err, c.appSecret, code)
	}
	if strings.TrimSpace(result.AccessToken) == "" {
		return nil, errors.New("Meta returned an empty business token")
	}
	return &result, nil
}

func (c *Client) SubscribeApp(ctx context.Context, accessToken, wabaID string) error {
	var response struct {
		Success bool            `json:"success"`
		Error   json.RawMessage `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, c.objectURL(wabaID, "subscribed_apps"), accessToken, map[string]any{}, &response); err != nil {
		return err
	}
	if !response.Success || len(response.Error) != 0 {
		return errors.New("Meta did not confirm the webhook subscription")
	}
	return nil
}

func (c *Client) GetPhoneNumber(ctx context.Context, accessToken, phoneNumberID string) (*PhoneNumber, error) {
	endpoint := c.objectURL(phoneNumberID, "") + "?fields=id,display_phone_number,verified_name,quality_rating,code_verification_status,is_on_biz_app,platform_type"
	var phone PhoneNumber
	if err := c.do(ctx, http.MethodGet, endpoint, accessToken, nil, &phone); err != nil {
		return nil, err
	}
	if phone.ID == "" {
		phone.ID = strings.TrimSpace(phoneNumberID)
	}
	return &phone, nil
}

func (c *Client) FindCoexistencePhone(ctx context.Context, accessToken, wabaID, requestedPhoneNumberID string) (*PhoneNumber, error) {
	requestedPhoneNumberID = strings.TrimSpace(requestedPhoneNumberID)
	endpoint := c.objectURL(wabaID, "phone_numbers") + "?fields=id,display_phone_number,verified_name,quality_rating,code_verification_status,is_on_biz_app,platform_type&limit=100"
	matches := make([]PhoneNumber, 0, 1)
	for page := 0; endpoint != ""; page++ {
		if page >= 20 {
			return nil, errors.New("Meta phone number pagination exceeded the safe limit")
		}
		var response struct {
			Data   []PhoneNumber `json:"data"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.do(ctx, http.MethodGet, endpoint, accessToken, nil, &response); err != nil {
			return nil, err
		}
		for _, phone := range response.Data {
			if requestedPhoneNumberID != "" && phone.ID != requestedPhoneNumberID {
				continue
			}
			if phone.IsOnBizApp && strings.EqualFold(strings.TrimSpace(phone.PlatformType), "CLOUD_API") {
				matches = append(matches, phone)
			} else if requestedPhoneNumberID != "" {
				return nil, errors.New("the selected number is not confirmed by Meta for WhatsApp Business App coexistence")
			}
		}
		var err error
		endpoint, err = c.nextPageURL(response.Paging.Next)
		if err != nil {
			return nil, err
		}
	}
	if len(matches) == 0 {
		return nil, errors.New("Meta returned no WhatsApp Business App coexistence number for this WABA")
	}
	if len(matches) > 1 {
		return nil, errors.New("Meta returned multiple coexistence numbers; select the number again in Embedded Signup")
	}
	return &matches[0], nil
}

func (c *Client) ValidatePhoneBelongsToWABA(ctx context.Context, accessToken, wabaID, phoneNumberID string) error {
	endpoint := c.objectURL(wabaID, "phone_numbers") + "?fields=id&limit=100"
	for page := 0; endpoint != ""; page++ {
		if page >= 20 {
			return errors.New("Meta phone number pagination exceeded the safe limit")
		}
		var response struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.do(ctx, http.MethodGet, endpoint, accessToken, nil, &response); err != nil {
			return err
		}
		for _, phone := range response.Data {
			if phone.ID == strings.TrimSpace(phoneNumberID) {
				return nil
			}
		}
		var err error
		endpoint, err = c.nextPageURL(response.Paging.Next)
		if err != nil {
			return err
		}
	}
	return errors.New("the selected phone number does not belong to the selected WhatsApp Business Account")
}

func (c *Client) ListTemplates(ctx context.Context, accessToken, wabaID string) ([]Template, error) {
	endpoint := c.objectURL(wabaID, "message_templates") + "?fields=id,name,status,category,language,components,rejected_reason&limit=100"
	templates := make([]Template, 0)
	for page := 0; endpoint != ""; page++ {
		if page >= 20 {
			return nil, errors.New("Meta template pagination exceeded the safe limit")
		}
		var response struct {
			Data   []Template      `json:"data"`
			Error  json.RawMessage `json:"error"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.do(ctx, http.MethodGet, endpoint, accessToken, nil, &response); err != nil {
			return nil, err
		}
		// Sync removes local templates absent from the completed catalog.
		// Only an explicit data array (including []) is an authoritative page.
		if response.Data == nil || len(response.Error) != 0 {
			return nil, errors.New("Meta did not return a complete template catalog")
		}
		templates = append(templates, response.Data...)
		var err error
		endpoint, err = c.nextPageURL(response.Paging.Next)
		if err != nil {
			return nil, err
		}
	}
	return templates, nil
}

var (
	individualPhone  = regexp.MustCompile(`^\+?[1-9][0-9]{6,14}$`)
	businessScopedID = regexp.MustCompile(`^[A-Z]{2}\.(?:ENT\.)?[A-Za-z0-9]{1,128}$`)
)

func (c *Client) Send(ctx context.Context, accessToken, phoneNumberID string, input SendRequest) (*SendResult, error) {
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
	}
	// Meta gives "to" precedence over "recipient". Send exactly one field
	// and preserve the entire BSUID, including any parent portfolio prefix.
	destination := strings.TrimSpace(input.To)
	switch {
	case businessScopedID.MatchString(destination):
		payload["recipient"] = destination
	case individualPhone.MatchString(destination):
		payload["to"] = destination
	default:
		return nil, errors.New("invalid WhatsApp recipient")
	}
	if input.Media != nil {
		if input.Text != "" || input.Reaction != nil || input.Template != nil ||
			!validMediaOrigin(accessToken, phoneNumberID) || !input.Media.valid() {
			return nil, ErrInvalidMedia
		}
		payload["type"] = input.Media.Kind
		payload[input.Media.Kind] = input.Media
	} else if input.Reaction != nil {
		payload["type"] = "reaction"
		payload["reaction"] = input.Reaction
	} else if input.Template != nil {
		template := map[string]any{
			"name": input.Template.Name,
			"language": map[string]string{
				"code": input.Template.Language,
			},
		}
		if len(input.Template.Components) > 0 && string(input.Template.Components) != "null" && string(input.Template.Components) != "[]" {
			var components any
			if err := json.Unmarshal(input.Template.Components, &components); err != nil {
				return nil, fmt.Errorf("invalid template components: %w", err)
			}
			template["components"] = components
		}
		payload["type"] = "template"
		payload["template"] = template
	} else {
		payload["type"] = "text"
		payload["text"] = map[string]any{"preview_url": false, "body": input.Text}
	}
	var response struct {
		Contacts []struct {
			WAID string `json:"wa_id"`
		} `json:"contacts"`
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Error   json.RawMessage `json:"error"`
		Success *bool           `json:"success"`
	}
	if err := c.do(ctx, http.MethodPost, c.objectURL(phoneNumberID, "messages"), accessToken, payload, &response); err != nil {
		if input.Media != nil {
			if IsDefinitiveRejection(err) {
				return nil, safeMediaError(err)
			}
			return nil, ErrSendOutcomeUnknown
		}
		var graphError *GraphError
		if errors.As(err, &graphError) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: Meta did not provide a definitive response", ErrSendOutcomeUnknown)
	}
	if len(response.Messages) != 1 || strings.TrimSpace(response.Messages[0].ID) == "" ||
		failedGraphReceipt(response.Error, response.Success) {
		return nil, ErrSendOutcomeUnknown
	}
	result := &SendResult{MessageID: response.Messages[0].ID}
	if len(response.Contacts) > 0 {
		result.WAID = response.Contacts[0].WAID
	}
	if input.Media != nil && (len(response.Contacts) > 1 || !c.safeMediaID(result.MessageID, accessToken) ||
		(result.WAID != "" && (!individualPhone.MatchString(result.WAID) || !c.safeMediaID(result.WAID, accessToken)))) {
		return nil, ErrSendOutcomeUnknown
	}
	return result, nil
}

func (c *Client) MarkRead(ctx context.Context, accessToken, phoneNumberID, messageID string) error {
	return c.markRead(ctx, accessToken, phoneNumberID, messageID, false)
}

// MarkReadAndType is a single signal on an incoming Cloud message. Meta
// clears the indicator on reply or expiry; it has no "paused" request.
func (c *Client) MarkReadAndType(ctx context.Context, accessToken, phoneNumberID, messageID string) error {
	return c.markRead(ctx, accessToken, phoneNumberID, messageID, true)
}

func (c *Client) markRead(ctx context.Context, accessToken, phoneNumberID, messageID string, typing bool) error {
	if strings.TrimSpace(phoneNumberID) == "" || strings.TrimSpace(messageID) == "" {
		return errors.New("missing Cloud read target")
	}
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"status":            "read",
		"message_id":        strings.TrimSpace(messageID),
	}
	if typing {
		payload["typing_indicator"] = map[string]string{"type": "text"}
	}
	return c.do(ctx, http.MethodPost, c.objectURL(phoneNumberID, "messages"), accessToken, payload, nil)
}

func (c *Client) objectURL(id, edge string) string {
	endpoint := c.baseURL + "/" + c.version + "/" + url.PathEscape(strings.TrimSpace(id))
	if strings.TrimSpace(edge) != "" {
		endpoint += "/" + strings.Trim(strings.TrimSpace(edge), "/")
	}
	return endpoint
}

func (c *Client) do(ctx context.Context, method, endpoint, accessToken string, payload any, target any) error {
	var body graphBody
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode Meta request: %w", err)
		}
		body = graphBody{reader: bytes.NewReader(raw), length: int64(len(raw)), contentType: "application/json"}
	}
	return c.doGraph(ctx, method, endpoint, accessToken, body, target)
}

type graphBody struct {
	reader      io.Reader
	length      int64
	contentType string
}

func (c *Client) graphProof(accessToken string) string {
	if strings.TrimSpace(accessToken) == "" || c.appSecret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(c.appSecret))
	_, _ = mac.Write([]byte(strings.TrimSpace(accessToken)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Client) doGraph(ctx context.Context, method, endpoint, accessToken string, body graphBody, target any) error {
	appSecretProof := c.graphProof(accessToken)
	if appSecretProof != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return errors.New("invalid Meta Graph endpoint")
		}
		query := parsed.Query()
		query.Set("appsecret_proof", appSecretProof)
		parsed.RawQuery = query.Encode()
		endpoint = parsed.String()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body.reader)
	if err != nil {
		return errors.New("could not create Meta Graph request")
	}
	if body.reader != nil {
		req.Header.Set("Content-Type", body.contentType)
		req.ContentLength = body.length
		req.GetBody = nil
	}
	if strings.TrimSpace(accessToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("Meta Graph API is unavailable")
	}
	defer resp.Body.Close()
	return redactGraphError(decodeGraphResponse(resp, target), accessToken, c.appSecret, appSecretProof)
}

func decodeGraphResponse(resp *http.Response, target any) error {
	const maxResponse = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return errors.New("could not read Meta Graph API response")
	}
	if len(raw) > maxResponse {
		return errors.New("Meta Graph API response too large")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var graphResponse struct {
			Messages json.RawMessage `json:"messages"`
			Success  bool            `json:"success"`
			Error    struct {
				Message      string `json:"message"`
				Type         string `json:"type"`
				Code         int    `json:"code"`
				ErrorSubcode int    `json:"error_subcode"`
				TraceID      string `json:"fbtrace_id"`
				IsTransient  bool   `json:"is_transient"`
			} `json:"error"`
		}
		// An apparent rejection carrying a send receipt is contradictory.
		// Do not classify it as definitive, even with a familiar error code.
		if err := json.Unmarshal(raw, &graphResponse); err != nil || graphResponse.Success || len(graphResponse.Messages) > 0 {
			return errors.New("invalid Meta Graph API error response")
		}
		message := strings.TrimSpace(graphResponse.Error.Message)
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return &GraphError{
			HTTPStatus:  resp.StatusCode,
			Message:     message,
			Type:        graphResponse.Error.Type,
			Code:        graphResponse.Error.Code,
			Subcode:     graphResponse.Error.ErrorSubcode,
			TraceID:     graphResponse.Error.TraceID,
			IsTransient: graphResponse.Error.IsTransient || resp.Header.Get("Retry-After") != "",
		}
	}
	if target == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return errors.New("invalid Meta Graph API response")
	}
	return nil
}

func sanitizePagingURL(value, allowedBaseURL string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	allowed, err := url.Parse(strings.TrimRight(strings.TrimSpace(allowedBaseURL), "/"))
	if err != nil || parsed.Scheme != allowed.Scheme || parsed.Host != allowed.Host {
		return ""
	}
	query := parsed.Query()
	query.Del("access_token")
	query.Del("appsecret_proof")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func (c *Client) nextPageURL(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	clean := sanitizePagingURL(value, c.baseURL)
	if clean == "" {
		return "", errors.New("Meta returned an invalid cross-origin paging URL")
	}
	return clean, nil
}

func redactGraphError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	graphError, ok := err.(*GraphError)
	if !ok {
		return err
	}
	redacted := *graphError
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret != "" {
			redacted.Message = strings.ReplaceAll(redacted.Message, secret, "[redacted]")
		}
	}
	return &redacted
}
