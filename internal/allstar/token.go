package allstar

import (
	"encoding/base64"
	"strings"
)

// ClipKey é o pedaço do id que cabe no start do Telegram: só letras e números, no máximo 62.
// O id novo do Allstar é um base64 de gid://beattles/Clip/<hex>. O hex é o que segue no link.
func ClipKey(id string) string {
	if key := relayKey(id); key != "" {
		return key
	}
	if tokenOK(id) {
		return id
	}
	return ""
}

func relayKey(id string) string {
	raw, err := base64.StdEncoding.DecodeString(id)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(id)
	}
	if err != nil || len(raw) == 0 {
		return ""
	}
	s := string(raw)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if !tokenOK(s) {
		return ""
	}
	return s
}

func tokenOK(s string) bool {
	if len(s) < 2 || len(s) > 62 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}
