package main

import "regexp"

var (
	phonePattern = regexp.MustCompile(`\+?\d[\d\s\-()]{8,}\d`)
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	tokenPattern = regexp.MustCompile(`(?i)(Bearer\s+[A-Za-z0-9._\-]+|sk-[A-Za-z0-9_\-]{8,})`)
)

// redactOutbound masks phone numbers, email addresses, and API tokens before a
// user message or support ticket leaves the trusted boundary to an external model.
func redactOutbound(text string) string {
	out := tokenPattern.ReplaceAllString(text, "[SECRET]")
	out = emailPattern.ReplaceAllString(out, "[EMAIL]")
	out = phonePattern.ReplaceAllString(out, "[PHONE]")
	return out
}
