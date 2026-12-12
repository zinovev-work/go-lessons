package main

import (
	"strings"
	"testing"
)

func TestRedactOutboundMasksSensitiveFields(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
		wantTag   string
	}{
		{
			name:      "marketplace phone and email",
			input:     "Покупатель просит возврат, тел +7 (999) 123-45-67, почта buyer@example.org",
			forbidden: []string{"123-45-67", "buyer@example.org"},
			wantTag:   "[PHONE]",
		},
		{
			name:      "investor bearer token and api key",
			input:     "Заголовок Authorization: Bearer tok_live_9911 и ключ sk-proj-abcd12345678",
			forbidden: []string{"tok_live_9911", "sk-proj-abcd12345678"},
			wantTag:   "[SECRET]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactOutbound(tc.input)
			t.Logf("redacted=%q", got)
			for _, bad := range tc.forbidden {
				if strings.Contains(got, bad) {
					t.Fatalf("leaked sensitive fragment %q in %q", bad, got)
				}
			}
			if !strings.Contains(got, tc.wantTag) {
				t.Fatalf("expected tag %s in %q", tc.wantTag, got)
			}
		})
	}
}
