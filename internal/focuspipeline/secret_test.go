package focuspipeline

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSecretCriticalNamesPlacesNotValues(t *testing.T) {
	hits := []SecretHit{{File: "a.go", Line: 12, Rule: "redact", Fingerprint: "f1"}, {File: "b.env", Fingerprint: "f2"}}
	c := SecretCritical(Pipeline{PR: &PRInfo{Number: 4}}, SecretAtGate, "", "card-9", hits)
	if c.Kind != CriticalSecret || c.CardID != "card-9" || c.PR != 4 || c.Detail != "a.go:12, b.env" {
		t.Fatalf("critical = %+v", c)
	}
	if !slices.Equal(c.Actions, []string{CriticalRetry, CriticalNotSecret, CriticalStop}) {
		t.Fatalf("actions = %v", c.Actions)
	}
	many := make([]SecretHit, 25)
	if got := SecretCritical(Pipeline{}, SecretPushRefused, "refs/heads/x", "", many); len(got.Hits) != SecretHitsMax {
		t.Fatalf("hits kept = %d", len(got.Hits))
	}
	en := CriticalTextOf(c, "Add login").EN
	if en.Buttons() != "Remove it, go on · Not a secret · Stop" || !strings.Contains(en.Why, "a.go:12") {
		t.Fatalf("en = %+v", en)
	}
	ko := CriticalTextOf(c, "로그인").KO
	if ko.Buttons() != "지우고 계속 · 비밀 아님 · 중지" {
		t.Fatalf("ko = %q", ko.Buttons())
	}
	long := SecretCritical(Pipeline{}, SecretPushRefused, "", "", []SecretHit{{File: strings.Repeat("deep/", 60) + "x.go", Line: 1}})
	if n := utf8.RuneCountInString(CriticalTextOf(long, "t").EN.Why); n > CriticalWhyMax {
		t.Fatalf("why is %d runes", n)
	}
	p := Pipeline{Critical: &c}
	if q := p.clone(); &q.Critical.Hits[0] == &p.Critical.Hits[0] {
		t.Fatal("clone shares hits")
	}
}

func TestAllowSecrets(t *testing.T) {
	hits := []SecretHit{{File: "a", Fingerprint: "f1"}, {File: "b", Fingerprint: "f2"}, {File: "c"}}
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	c := SecretCritical(Pipeline{}, SecretPushRefused, "", "", hits[:1])
	p := AllowSecretsOf(Pipeline{}, c, now)
	p = AllowSecrets(p, hits[:1])
	if !slices.Equal(p.SecretsAllowed, []string{"f1"}) || !p.UpdatedAt.Equal(now) {
		t.Fatalf("allowed = %v", p.SecretsAllowed)
	}
	if left := UnallowedSecrets(p, hits); len(left) != 2 || left[0].File != "b" || left[1].File != "c" {
		t.Fatalf("left = %+v", left)
	}
	if q := p.clone(); &q.SecretsAllowed[0] == &p.SecretsAllowed[0] {
		t.Fatal("clone shares the allowed list")
	}
}

func TestSecretGoOnPrompt(t *testing.T) {
	c := SecretCritical(Pipeline{}, SecretPushRefused, "", "", []SecretHit{{File: "a.go", Line: 3}})
	if got := SecretGoOnPrompt(c, true); !strings.Contains(got, "not a secret") || !strings.Contains(got, "a.go:3") {
		t.Fatalf("not a secret: %q", got)
	}
	if got := SecretGoOnPrompt(c, false); !strings.Contains(got, "Remove it") || !strings.Contains(got, "--force-with-lease") {
		t.Fatalf("remove: %q", got)
	}
}
