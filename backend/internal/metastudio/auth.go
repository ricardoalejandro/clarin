package metastudio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Paid       = "ads"
	Social     = "social"
	ReturnPath = "/api/meta/oauth/callback"
)

var (
	appNumber     = regexp.MustCompile(`^[1-9][0-9]{4,39}$`)
	versionNumber = regexp.MustCompile(`^v[0-9]{1,2}\.[0-9]$`)
	oauthState    = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

func ValidProvider(provider string) bool { return provider == Paid || provider == Social }
func ValidState(s string) bool           { return oauthState.MatchString(s) }
func Nonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type OAuth struct {
	Version, PublicURL, AdsAppID, SocialAppID, SocialSecret, SocialConfigID string
	HTTP                                                                    *http.Client
}

func (o OAuth) Callback() string {
	base, err := url.Parse(strings.TrimRight(o.PublicURL, "/"))
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.Fragment != "" || base.RawQuery != "" || base.Path != "" || base.ForceQuery {
		return ""
	}
	return base.String() + ReturnPath
}
func (o OAuth) Ready(provider string) bool {
	if o.Callback() == "" || !versionNumber.MatchString(o.Version) {
		return false
	}
	if provider == Paid {
		return appNumber.MatchString(o.AdsAppID)
	}
	return provider == Social && appNumber.MatchString(o.SocialAppID) && o.SocialSecret != "" && (o.SocialConfigID == "" || appNumber.MatchString(o.SocialConfigID))
}

type Login struct {
	Provider string `json:"provider"`
	State    string `json:"-"`
	Verifier string `json:"verifier,omitempty"`
	Redirect string `json:"redirect"`
	ClientID string `json:"client_id"`
	Code     string `json:"code,omitempty"`
}
type Grant struct {
	Token   string `json:"access_token"`
	Expires int64  `json:"expires_in"`
}

func (g Grant) Deadline() *time.Time {
	if g.Expires <= 0 {
		return nil
	}
	d := time.Now().Add(time.Duration(min(g.Expires, int64(366*86400))) * time.Second)
	return &d
}

func (o OAuth) Begin(provider string, write, advanced bool) (Login, string, error) {
	return o.BeginWithInsights(provider, write, advanced, InsightPermissions{})
}

// Additional read grants must be explicitly selected for each network.
type InsightPermissions struct {
	Facebook  bool `json:"facebook"`
	Instagram bool `json:"instagram"`
}

func (o OAuth) BeginWithInsights(provider string, write, advanced bool, metrics InsightPermissions) (Login, string, error) {
	var a Login
	if (metrics.Facebook || metrics.Instagram) && (provider != Social || o.SocialConfigID != "") {
		return a, "", ErrArguments
	}
	if !o.Ready(provider) {
		return a, "", notice("Falta completar la configuración de Meta en el servidor.")
	}
	state, err := Nonce()
	if err != nil {
		return a, "", ErrUnavailable
	}
	a = Login{State: state, Provider: provider, Redirect: o.Callback(), ClientID: o.SocialAppID}
	query := url.Values{"state": {state}, "response_type": {"code"}, "redirect_uri": {a.Redirect}}
	if provider == Paid {
		// Meta Ads MCP is a public PKCE client. In particular, the app secret
		// used by Facebook Login for Pages must NEVER be sent on this grant.
		a.ClientID = o.AdsAppID
		a.Verifier, err = Nonce()
		if err != nil {
			return a, "", ErrUnavailable
		}
		query.Set("code_challenge", Hash(a.Verifier))
		query.Set("code_challenge_method", "S256")
		query.Set("resource", AdsEndpoint)
		scopes := []string{"ads_mcp_management", "ads_read"}
		if write {
			scopes = append(scopes, "ads_management")
		}
		if advanced {
			scopes = append(scopes, "pages_show_list", "instagram_basic", "business_management")
			if write {
				scopes = append(scopes, "catalog_management", "pages_manage_ads", "facebook_branded_content_ads_brand", "instagram_branded_content_ads_brand")
			}
		}
		query.Set("scope", strings.Join(scopes, " "))
	} else if o.SocialConfigID != "" {
		query.Set("config_id", o.SocialConfigID)
	} else {
		scopes := []string{"pages_show_list", "pages_read_engagement", "instagram_basic"}
		if write {
			scopes = append(scopes, "pages_manage_posts", "instagram_content_publish")
		}
		// Roles assigned through Business Manager require another grant for
		// IG /media reads and a distinct one for /media and /media_publish
		// writes. Never request ads_management for this social connection.
		if advanced {
			scopes = append(scopes, "business_management")
			if write {
				scopes = append(scopes, "ads_read")
			}
		}
		if metrics.Facebook {
			scopes = append(scopes, "read_insights")
		}
		if metrics.Instagram {
			scopes = append(scopes, "instagram_manage_insights")
		}
		query.Set("scope", strings.Join(scopes, ","))
	}
	query.Set("client_id", a.ClientID)
	return a, "https://www.facebook.com/" + o.Version + "/dialog/oauth?" + query.Encode(), nil
}

func (o OAuth) Exchange(ctx context.Context, a Login) (Grant, error) {
	var result Grant
	if !o.Ready(a.Provider) || a.Redirect != o.Callback() || len(a.Code) < 1 || len(a.Code) > 8192 {
		return result, ErrCredentials
	}
	values := url.Values{"client_id": {a.ClientID}, "code": {a.Code}, "grant_type": {"authorization_code"}, "redirect_uri": {a.Redirect}}
	if a.Provider == Paid {
		if a.ClientID != o.AdsAppID || !ValidState(a.Verifier) {
			return result, ErrCredentials
		}
		values.Set("code_verifier", a.Verifier)
		values.Set("resource", AdsEndpoint)
	} else {
		if a.ClientID != o.SocialAppID {
			return result, ErrCredentials
		}
		values.Set("client_secret", o.SocialSecret)
	}
	endpoint := "https://graph.facebook.com/" + o.Version + "/oauth/access_token"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return result, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := transport(o.HTTP).Do(req)
	if err != nil {
		return result, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, ErrCredentials
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return result, ErrUnavailable
	}
	// Some Graph versions serialize expires_in as a decimal string.
	var raw struct {
		Token   string      `json:"access_token"`
		Expires json.Number `json:"expires_in"`
	}
	if json.Unmarshal(data, &raw) != nil || !ValidToken(raw.Token) {
		return result, ErrCredentials
	}
	result.Token = raw.Token
	if raw.Expires != "" {
		result.Expires, err = strconv.ParseInt(string(raw.Expires), 10, 64)
		if err != nil || result.Expires < 0 {
			return Grant{}, ErrCredentials
		}
	}
	return result, nil
}
