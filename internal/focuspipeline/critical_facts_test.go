package focuspipeline

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCriticalFingerprintIsStableAndSensitive(t *testing.T) {
	a := CriticalFingerprint("r", map[string]string{"x": "1", "y": "2"})
	if a != CriticalFingerprint("r", map[string]string{"y": "2", "x": "1"}) {
		t.Fatal("key order changed the fingerprint")
	}
	if a == CriticalFingerprint("r", map[string]string{"x": "1", "y": "3"}) || a == CriticalFingerprint("s", map[string]string{"x": "1", "y": "2"}) {
		t.Fatal("different facts, same fingerprint")
	}
}

func TestNoteCriticalNotRaisedOncePerFingerprint(t *testing.T) {
	now := time.Date(2026, 12, 6, 5, 0, 0, 0, time.UTC)
	p := Pipeline{}
	facts := map[string]string{"branch": "main"}
	fp := CriticalFingerprint(NotRaisedDefaultUnmoved, facts)
	long := "git push origin main\n" + strings.Repeat("x", 10)
	p = NoteCriticalNotRaised(p, fp, NotRaisedDefaultUnmoved, long, facts, now)
	p = NoteCriticalNotRaised(p, fp, NotRaisedDefaultUnmoved, long, facts, now)
	n := 0
	for _, c := range p.Cards {
		if c.Kind == CardNotice && c.Title == NoticeCriticalNotRaised {
			n++
			if strings.Contains(string(c.Payload), "xxxx") {
				t.Fatalf("only the first line of the command belongs in the card: %s", c.Payload)
			}
		}
	}
	if n != 1 || !CriticalFactsSeen(p, fp) {
		t.Fatalf("notices = %d, seen = %v", n, p.CriticalSeen)
	}
	if CriticalFactsSeen(p, "") || MarkCriticalFactsSeen(p, "").CriticalSeen == nil {
		t.Fatal("an empty fingerprint is never seen and never marked")
	}
}

func TestMarkCriticalFactsSeenKeepsTheLatest(t *testing.T) {
	p := Pipeline{}
	for i := 0; i < maxCriticalSeen+5; i++ {
		p = MarkCriticalFactsSeen(p, "fp"+strconv.Itoa(i))
	}
	if len(p.CriticalSeen) != maxCriticalSeen || CriticalFactsSeen(p, "fp0") || !CriticalFactsSeen(p, "fp"+strconv.Itoa(maxCriticalSeen+4)) {
		t.Fatalf("seen = %v", p.CriticalSeen)
	}
	if q := p.clone(); len(q.CriticalSeen) != len(p.CriticalSeen) {
		t.Fatal("clone dropped the list")
	}
}
