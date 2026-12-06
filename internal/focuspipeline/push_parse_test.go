package focuspipeline

import "testing"

func TestIrreversiblePushReadsTheRealTarget(t *testing.T) {
	cases := []struct {
		name    string
		command string
		current string
		kind    string // "" = not irreversible
		branch  string
	}{
		{"the dogfooding command", `git push -u origin HEAD 2>&1 | tail -4 && gh pr create --base main --title "fix(focus): x" --body "main"`, "tars/session-1", "", ""},
		{"set upstream and pr create", "git push -u origin HEAD && gh pr create --base main --title x", "feat/x", "", ""},
		{"head on the default branch", "git push origin HEAD", "main", PushKindDefaultBranch, "main"},
		{"bare push on the default branch", "git push", "main", PushKindDefaultBranch, "main"},
		{"bare push on a task branch", "git push", "feat/x", "", ""},
		{"explicit main", "git push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"head to main", "git push origin HEAD:main", "feat/x", PushKindDefaultBranch, "main"},
		{"head to refs/heads/main", "git push origin HEAD:refs/heads/main", "feat/x", PushKindDefaultBranch, "main"},
		{"to master", "git push origin feat/x:master", "feat/x", PushKindDefaultBranch, "master"},
		{"branch with main in its name", "git push origin feat/main-menu", "feat/main-menu", "", ""},
		{"branch named like the default in a source only", "git push origin main:feat/x", "feat/x", "", ""},
		{"chained after cd", "cd repo && git push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"chained with semicolon", "git status; git push origin feat/x; echo main", "feat/x", "", ""},
		{"or chain", "git push origin feat/x || git push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"git -C dir push", "git -C ../other push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"git -C dir push own branch", "git -C ../other push -u origin feat/x", "feat/x", "", ""},
		{"git -c option", "git -c push.default=current push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"quoted refspec", `git push origin "HEAD:main"`, "feat/x", PushKindDefaultBranch, "main"},
		{"single quoted refspec", `git push origin 'feat/x'`, "feat/x", "", ""},
		{"quoted text that mentions push", `echo "git push --force origin main"`, "feat/x", "", ""},
		{"commit message that mentions push", `git commit -m "do not git push --force"`, "feat/x", "", ""},
		{"env prefix", "GIT_SSH_COMMAND=ssh git push --force origin feat/x", "feat/x", PushKindForce, ""},
		{"force", "git push --force origin feat/x", "feat/x", PushKindForce, ""},
		{"force short", "git push -f", "feat/x", PushKindForce, ""},
		{"force combined short", "git push -fu origin feat/x", "feat/x", PushKindForce, ""},
		{"force after remote", "git push origin -f", "feat/x", PushKindForce, ""},
		{"plus refspec", "git push origin +feat/x", "feat/x", PushKindForce, ""},
		{"force with lease is the normal flow", "git push --force-with-lease origin feat/x", "feat/x", "", ""},
		{"force with lease value", "git push --force-with-lease=feat/x:abc123 --force-if-includes origin feat/x", "feat/x", "", ""},
		{"force with lease to main", "git push --force-with-lease origin HEAD:main", "feat/x", PushKindDefaultBranch, "main"},
		{"delete", "git push origin --delete feat/x", "main", PushKindDelete, ""},
		{"delete short", "git push -d origin feat/x", "main", PushKindDelete, ""},
		{"delete colon", "git push origin :feat/x", "main", PushKindDelete, ""},
		{"delete colon refs", "git push origin :refs/heads/feat/x", "main", PushKindDelete, ""},
		{"mirror", "git push --mirror", "feat/x", PushKindMirror, ""},
		{"no verify", "git push --no-verify origin feat/x", "feat/x", PushKindNoVerify, ""},
		{"all branches is not by itself", "git push --all origin", "feat/x", "", ""},
		{"tags", "git push --follow-tags origin feat/x", "feat/x", "", ""},
		{"push option value", "git push -o ci.skip origin feat/x", "feat/x", "", ""},
		{"head with unknown branch", "git push origin HEAD", "", "", ""},
		{"bash -c", `bash -c "git push --force origin feat/x"`, "feat/x", PushKindForce, ""},
		{"eval", `eval 'git push origin main'`, "feat/x", PushKindDefaultBranch, "main"},
		{"line break", "git add -A\ngit push origin main", "feat/x", PushKindDefaultBranch, "main"},
		{"redirect is not a separator", "git push origin feat/x 2>&1", "feat/x", "", ""},
		{"not a push", "git pull origin main", "feat/x", "", ""},
		{"gh pr create alone", "gh pr create --base main --title x", "feat/x", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hit, ok := IrreversiblePush(ParsePushes(tc.command), PushContext{Current: tc.current})
			if tc.kind == "" {
				if ok {
					t.Fatalf("%q: unexpected hit %+v", tc.command, hit)
				}
				return
			}
			if !ok || hit.Kind != tc.kind || hit.Branch != tc.branch {
				t.Fatalf("%q: hit = %+v, %v; want kind %q branch %q", tc.command, hit, ok, tc.kind, tc.branch)
			}
		})
	}
}

func TestParsePushesReadsRemoteAndRefspecs(t *testing.T) {
	pushes := ParsePushes(`git -C sub push -u origin HEAD:refs/heads/x +y:z && git push --repo=up`)
	if len(pushes) != 2 {
		t.Fatalf("pushes = %+v", pushes)
	}
	a := pushes[0]
	if a.Dir != "sub" || a.Remote != "origin" || !a.SetUp || len(a.Refspecs) != 2 {
		t.Fatalf("first = %+v", a)
	}
	if a.Refspecs[0] != (PushRefspec{Src: "HEAD", Dst: "refs/heads/x"}) || a.Refspecs[1] != (PushRefspec{Src: "y", Dst: "z", Force: true}) {
		t.Fatalf("refspecs = %+v", a.Refspecs)
	}
	if pushes[1].Remote != "up" {
		t.Fatalf("second = %+v", pushes[1])
	}
}

func TestIrreversiblePushHonoursTheRemotesDefaultBranch(t *testing.T) {
	pc := PushContext{Current: "feat/x", Defaults: []string{"trunk"}}
	if _, ok := IrreversiblePush(ParsePushes("git push origin main"), pc); ok {
		t.Fatal("main is not this remote's default branch")
	}
	if hit, ok := IrreversiblePush(ParsePushes("git push origin HEAD:trunk"), pc); !ok || hit.Branch != "trunk" {
		t.Fatalf("hit = %+v, %v", hit, ok)
	}
}

func TestIrreversibleMatchInDoesNotReadOtherCommandsAsPushes(t *testing.T) {
	command := "git push -u origin HEAD && gh pr create --base main --title x"
	if rule, ok := IrreversibleMatch(command, nil); ok {
		t.Fatalf("matched %s", rule)
	}
	hit, ok := IrreversibleMatchIn("git push origin HEAD", nil, PushContext{Current: "main"})
	if !ok || hit.Push == nil || hit.Push.Branch != "main" || hit.Rule == "" {
		t.Fatalf("hit = %+v, %v", hit, ok)
	}
	// Other rules still read the whole line.
	if _, ok := IrreversibleMatch("git push origin feat/x && gh pr close 3", nil); !ok {
		t.Fatal("gh pr close in a chain should still match")
	}
}

func TestParsePushesWrappersAndShapes(t *testing.T) {
	cases := []struct {
		command string
		want    int
	}{
		{"env GIT_TERMINAL_PROMPT=0 git push origin main", 1},
		{"sudo git push origin main", 1},
		{"time git push origin main", 1},
		{"command git push origin main", 1},
		{"/usr/bin/git push origin main", 1},
		{`sh -c 'git push origin main && git push origin x'`, 2},
		{`bash -lc "git push origin main"`, 1},
		{`bash -c "bash -c \"bash -c 'bash -c \\\"git push\\\"'\""`, 0}, // nesting is bounded
		{"git --no-pager push origin main", 1},
		{"git -Cdir push origin main", 1},
		{"git push -- origin main", 1},
		{"git push origin main \\\n  --force", 1},
		{"(git push origin main)", 1},
		{"{ git push origin main; }", 1},
		{"git push --repo=up main", 1},
		{"git push --signed=if-asked --receive-pack=x origin main", 1},
		{"git push --exec x origin main", 1},
		{`git push origin "feat/a b"`, 1},
		{"git status", 0},
		{"", 0},
		{"git", 0},
	}
	for _, tc := range cases {
		if got := len(ParsePushes(tc.command)); got != tc.want {
			t.Errorf("%q: %d pushes, want %d", tc.command, got, tc.want)
		}
	}
	if ps := ParsePushes("git push --delete origin a b"); len(ps) != 1 || len(ps[0].Refspecs) != 2 || !ps[0].Refspecs[0].Delete || ps[0].Refspecs[1].Dst != "b" {
		t.Fatalf("delete refspecs = %+v", ps)
	}
	if ps := ParsePushes("git push --all origin"); len(ps) != 1 || !ps[0].All || len(pushDestinations(ps[0], "main")) != 0 {
		t.Fatalf("--all = %+v", ps)
	}
	if ps := ParsePushes("git push --repo=up main"); ps[0].Remote != "up" || len(ps[0].Refspecs) != 1 {
		t.Fatalf("--repo = %+v", ps)
	}
	if got := skipEnvAssignments([]string{"A=b", "C=d", "git"}); len(got) != 1 {
		t.Fatalf("env words = %v", got)
	}
}

func TestIrreversiblePushesReportsEveryPush(t *testing.T) {
	pushes := ParsePushes("git push origin main; git push origin feat/x; git push --force origin other")
	hits := IrreversiblePushes(pushes, PushContext{Current: "feat/x"})
	if len(hits) != 2 || hits[0].Kind != PushKindDefaultBranch || hits[1].Kind != PushKindForce {
		t.Fatalf("hits = %+v", hits)
	}
	hit, ok := IrreversibleMatchIn("git push origin main && gh pr close 3", nil, PushContext{Current: "feat/x"})
	if !ok || len(hit.Pushes) != 1 || hit.Rule != PushRule(hit.Pushes[0]) || hit.Other != "Bash(*gh pr close*)" {
		t.Fatalf("hit = %+v", hit)
	}
	if got := PushRule(PushHit{Push: GitPush{Segment: "git push origin HEAD"}, Kind: PushKindDefaultBranch}); got != "git push (default_branch)" {
		t.Fatalf("rule = %q", got)
	}
}
