package procscope

import (
	"strings"
	"testing"
)

func TestNewGivesDistinctTokensWithPrefix(t *testing.T) {
	a, b := New("turn"), New("turn")
	if a.Token() == b.Token() {
		t.Fatalf("two scopes share a token: %q", a.Token())
	}
	if !strings.HasPrefix(a.Token(), "turn-") {
		t.Fatalf("token %q lacks its prefix", a.Token())
	}
	if got := a.Env(); got != EnvKey+"="+a.Token() {
		t.Fatalf("Env() = %q", got)
	}
	if got := New("a b/../c").Token(); !strings.HasPrefix(got, "abc-") {
		t.Fatalf("prefix not cleaned: %q", got)
	}
	var none *Scope
	if none.Env() != "" || none.Token() != "" {
		t.Fatal("nil scope must have no marker")
	}
	none.Add(1234)
	if n := none.Close(t.Context(), 0); n != 0 {
		t.Fatalf("nil scope closed %d", n)
	}
}

func TestEnvironHasTokenMatchesWholeEntryOnly(t *testing.T) {
	env := []byte("PATH=/bin\x00TARS_PROC_SCOPE=abc123\x00HOME=/tmp\x00")
	if !EnvironHasToken(env, "abc123") {
		t.Fatal("exact marker not found")
	}
	for _, token := range []string{"abc", "abc1234", "bc123", ""} {
		if EnvironHasToken(env, token) {
			t.Fatalf("token %q matched by prefix or substring", token)
		}
	}
	if EnvironHasToken([]byte("X_TARS_PROC_SCOPE=abc123\x00"), "abc123") {
		t.Fatal("matched a different key")
	}
}

func TestParseTable(t *testing.T) {
	out := "  10     1    10 Sun Dec  6 06:55:00 2026\n" +
		"  11    10    10 Sun Dec  6 06:55:01 2026\n" +
		"junk\n" +
		"x 1 1 Sun\n"
	table := parseTable(out)
	if len(table) != 2 {
		t.Fatalf("table = %v", table)
	}
	if p := table[11]; p.ppid != 10 || p.pgid != 10 || p.start != "Sun Dec 6 06:55:01 2026" {
		t.Fatalf("row 11 = %+v", p)
	}
}

func TestGrowFollowsParentsAndGroupsButNotReusedPIDs(t *testing.T) {
	table := map[int]proc{
		100: {pid: 100, ppid: 50, pgid: 100, start: "a"},  // root, group leader
		101: {pid: 101, ppid: 100, pgid: 100, start: "b"}, // child
		102: {pid: 102, ppid: 1, pgid: 100, start: "c"},   // reparented, same group
		103: {pid: 103, ppid: 101, pgid: 103, start: "d"}, // grandchild in its own group
		104: {pid: 104, ppid: 103, pgid: 103, start: "e"}, // its child
		200: {pid: 200, ppid: 1, pgid: 200, start: "f"},   // unrelated
		300: {pid: 300, ppid: 300, pgid: 300, start: "g"}, // reused pid of a former member
		301: {pid: 301, ppid: 300, pgid: 300, start: "h"}, // child of the reused pid
		400: {pid: 400, ppid: 100, pgid: 100, start: "i"}, // protected
	}
	members := map[int]string{100: "a", 300: "old"}
	settle(members, table, map[int]bool{400: true})
	for _, pid := range []int{100, 101, 102, 103, 104} {
		if _, ok := members[pid]; !ok {
			t.Errorf("pid %d not in scope", pid)
		}
	}
	for _, pid := range []int{200, 301, 400} {
		if _, ok := members[pid]; ok {
			t.Errorf("pid %d joined the scope", pid)
		}
	}
	// An exited member still owns what it left behind in its group.
	members = map[int]string{500: "z"}
	settle(members, map[int]proc{501: {pid: 501, ppid: 1, pgid: 500, start: "y"}}, nil)
	if _, ok := members[501]; !ok {
		t.Fatal("orphan of an exited group leader not found")
	}
	// A member added after it had already exited carries no start time. A
	// process running under that pid now reused it: neither its children
	// nor its group join the scope.
	members = map[int]string{600: ""}
	settle(members, map[int]proc{
		600: {pid: 600, ppid: 1, pgid: 600, start: "reused"},
		601: {pid: 601, ppid: 600, pgid: 601, start: "child"},
		602: {pid: 602, ppid: 1, pgid: 600, start: "group"},
	}, nil)
	for _, pid := range []int{601, 602} {
		if _, ok := members[pid]; ok {
			t.Errorf("pid %d of a process that reused a gone member's pid joined the scope", pid)
		}
	}
	// While it is gone, what it left in its group is still the scope's.
	members = map[int]string{700: ""}
	settle(members, map[int]proc{701: {pid: 701, ppid: 1, pgid: 700, start: "left"}}, nil)
	if _, ok := members[701]; !ok {
		t.Fatal("orphan of a member gone before it was added not found")
	}
}

// settle is one look's work on a table: expire, then grow.
func settle(members map[int]string, table map[int]proc, protected map[int]bool) map[int]bool {
	expired := map[int]bool{}
	expire(members, expired, table)
	grow(members, expired, table, protected)
	return expired
}

// A dead member vouches for its group only while every look still finds the
// group (or a child of it): once a look finds it empty, the pid may be
// reused, and a later group with that id is someone else's.
func TestExpireEndsADeadMembersVouchingOnceItsGroupIsGone(t *testing.T) {
	members := map[int]string{100: "shell"}
	expired := map[int]bool{}
	look := func(table map[int]proc) {
		expire(members, expired, table)
		grow(members, expired, table, nil)
	}

	// The shell exits; what it backgrounded is still in its group.
	look(map[int]proc{101: {pid: 101, ppid: 1, pgid: 100, start: "bg"}})
	if _, ok := members[101]; !ok || expired[100] {
		t.Fatalf("what the shell left in its group: members %v expired %v", members, expired)
	}
	// The group stays alive through another process: still the shell's.
	look(map[int]proc{
		101: {pid: 101, ppid: 1, pgid: 100, start: "bg"},
		102: {pid: 102, ppid: 1, pgid: 100, start: "bg2"},
	})
	if _, ok := members[102]; !ok || expired[100] {
		t.Fatal("a process in the still-living group did not join")
	}
	// The group empties: the shell vouches for nothing from now on.
	look(map[int]proc{})
	if !expired[100] {
		t.Fatal("a dead member with an empty group did not expire")
	}
	// Pid 100 comes back as a user's group leader, which starts a child and
	// exits: the child is in group 100 but is not the turn's.
	look(map[int]proc{300: {pid: 300, ppid: 1, pgid: 100, start: "later"}})
	if _, ok := members[300]; ok {
		t.Fatal("a process in a group that reused an expired member's pid joined")
	}
	// A member running under another start time was reused: expired too.
	members[200], members[201] = "old", ""
	look(map[int]proc{
		200: {pid: 200, ppid: 1, pgid: 200, start: "new"},
		201: {pid: 201, ppid: 1, pgid: 201, start: "any"},
	})
	if !expired[200] || !expired[201] {
		t.Fatalf("reused running members not expired: %v", expired)
	}
}
