package domain

import "regexp"

// Accept only an exact, single identifier under ChatGPT's registered callback
// path. Avoid interpreting URL userinfo, escaped path segments or nested hosts.
var mcpChatGPTCallback = regexp.MustCompile(`^https://chatgpt\.com/connector/oauth/[a-zA-Z0-9_-]{1,256}$`)

func ValidMCPChatGPTRedirect(raw string) bool { return mcpChatGPTCallback.MatchString(raw) }
