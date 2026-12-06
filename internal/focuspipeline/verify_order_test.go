package focuspipeline

import (
	"reflect"
	"testing"
	"time"
)

func TestScheduleVerify(t *testing.T) {
	cmds := []string{"lint", "unit", "e2e-console", "vet"}
	fail := func(c string) VerificationResult { return VerificationResult{Command: c, ExitCode: 1} }
	pass := func(c string) VerificationResult { return VerificationResult{Command: c, Passed: true} }
	cases := []struct {
		name      string
		commands  []string
		last      []VerificationResult
		unchanged map[string]bool
		want      VerifySchedule
	}{
		{
			name:     "first verification runs everything in order",
			commands: cmds,
			want:     VerifySchedule{Order: []int{0, 1, 2, 3}},
		},
		{
			name:      "a blocked gate's retry has no failed-first group but reuses passes on the same tree",
			commands:  cmds,
			unchanged: map[string]bool{"lint": true, "e2e-console": true},
			want:      VerifySchedule{Order: []int{1, 3}, Reused: map[int]string{0: VerifyUnchangedTree, 2: VerifyUnchangedTree}},
		},
		{
			name:     "re-verification runs last time's failures first, in list order",
			commands: cmds,
			last:     []VerificationResult{pass("lint"), fail("unit"), pass("e2e-console"), fail("vet")},
			want:     VerifySchedule{Order: []int{1, 3, 0, 2}, First: 2},
		},
		{
			name:     "a command not run last time is part of the rest",
			commands: cmds,
			last:     []VerificationResult{fail("lint"), {Command: "unit", NotRun: true, Reason: VerifyStoppedEarly}},
			want:     VerifySchedule{Order: []int{0, 1, 2, 3}, First: 1},
		},
		{
			name:      "a command that passed on this tree is reused, a failed one never",
			commands:  cmds,
			last:      []VerificationResult{pass("lint"), fail("unit"), pass("e2e-console"), pass("vet")},
			unchanged: map[string]bool{"lint": true, "unit": true, "e2e-console": true},
			want:      VerifySchedule{Order: []int{1, 3}, First: 1, Reused: map[int]string{0: VerifyUnchangedTree, 2: VerifyUnchangedTree}},
		},
		{
			name:     "an edited list: the failed command is gone, so everything runs",
			commands: []string{"lint", "build"},
			last:     []VerificationResult{pass("lint"), fail("unit")},
			want:     VerifySchedule{Order: []int{0, 1}},
		},
		{
			name:     "an end-to-end failure puts no shell command first",
			commands: cmds,
			last:     []VerificationResult{pass("lint"), {Command: "@App goal", E2E: true}},
			want:     VerifySchedule{Order: []int{0, 1, 2, 3}},
		},
		{
			name: "empty list",
			last: []VerificationResult{fail("lint")},
			want: VerifySchedule{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ScheduleVerify(tc.commands, tc.last, tc.unchanged)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ScheduleVerify = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestVerifyScheduleStopAfter(t *testing.T) {
	cases := []struct {
		name      string
		s         VerifySchedule
		done      int
		anyFailed bool
		want      bool
	}{
		{"first verification never stops", VerifySchedule{Order: []int{0, 1}}, 1, true, false},
		{"stops after the failed group when one failed again", VerifySchedule{Order: []int{1, 0, 2}, First: 1}, 1, true, true},
		{"goes on when the failed group passed", VerifySchedule{Order: []int{1, 0, 2}, First: 1}, 1, false, false},
		{"not in the middle of the failed group", VerifySchedule{Order: []int{1, 2, 0}, First: 2}, 1, true, false},
		{"not after the failed group", VerifySchedule{Order: []int{1, 0, 2}, First: 1}, 2, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.StopAfter(tc.done, tc.anyFailed); got != tc.want {
				t.Fatalf("StopAfter = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAssembleVerification(t *testing.T) {
	cmds := []string{"lint", "unit", "e2e-console"}
	cases := []struct {
		name   string
		ran    map[int]VerificationResult
		reused map[int]string
		want   Verification
	}{
		{
			name: "every command ran and passed",
			ran: map[int]VerificationResult{
				0: {Command: "lint", Passed: true}, 1: {Command: "unit", Passed: true}, 2: {Command: "e2e-console", Passed: true},
			},
			want: Verification{Passed: true, Results: []VerificationResult{
				{Command: "lint", Passed: true}, {Command: "unit", Passed: true}, {Command: "e2e-console", Passed: true},
			}},
		},
		{
			name: "stopped early: the rest is not run and the verification fails",
			ran:  map[int]VerificationResult{1: {Command: "unit", ExitCode: 2}},
			want: Verification{Results: []VerificationResult{
				{Command: "lint", NotRun: true, Reason: VerifyStoppedEarly},
				{Command: "unit", ExitCode: 2},
				{Command: "e2e-console", NotRun: true, Reason: VerifyStoppedEarly},
			}},
		},
		{
			name: "commands not reached never count as passed, even when all that ran passed",
			ran:  map[int]VerificationResult{0: {Command: "lint", Passed: true}},
			want: Verification{Results: []VerificationResult{
				{Command: "lint", Passed: true},
				{Command: "unit", NotRun: true, Reason: VerifyStoppedEarly},
				{Command: "e2e-console", NotRun: true, Reason: VerifyStoppedEarly},
			}},
		},
		{
			name:   "a reused pass on an unchanged tree counts with its reason",
			ran:    map[int]VerificationResult{1: {Command: "unit", Passed: true}},
			reused: map[int]string{0: VerifyUnchangedTree, 2: VerifyUnchangedTree},
			want: Verification{Passed: true, Results: []VerificationResult{
				{Command: "lint", Passed: true, Reused: VerifyUnchangedTree},
				{Command: "unit", Passed: true},
				{Command: "e2e-console", Passed: true, Reused: VerifyUnchangedTree},
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AssembleVerification(cmds, tc.ran, tc.reused)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("AssembleVerification = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := AssembleVerification(nil, nil, nil); !got.Passed || len(got.Results) != 0 {
		t.Fatalf("empty list = %+v, want a passing verification with no results", got)
	}
}

func TestNotRunResultsAreNeitherFailuresNorPasses(t *testing.T) {
	v := Verification{Results: []VerificationResult{
		{Command: "lint", NotRun: true, Reason: VerifyStoppedEarly},
		{Command: "unit", ExitCode: 3, Excerpt: "boom"},
	}}
	fact := failureFact(v, 1)
	if fact.Command != "unit" || fact.ExitCode != 3 {
		t.Fatalf("failureFact picked %q (exit %d), want the command that ran and failed", fact.Command, fact.ExitCode)
	}

	p := Pipeline{Plan: &Plan{Checks: []PlanCheck{{Label: "Lint", Command: "lint"}, {Label: "Unit", Command: "unit"}}}}
	p.recordCheckResults(v, time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	if p.CheckResults[0].State != CheckNotRun || p.CheckResults[1].State != CheckFailed {
		t.Fatalf("check results = %+v, want not_run then failed", p.CheckResults)
	}
}
