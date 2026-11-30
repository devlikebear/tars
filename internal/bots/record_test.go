package bots

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func sample() Record {
	return Record{
		ID:           "writer",
		Name:         "글쓴이",
		Role:         "Writes the words people read",
		Tier:         "standard",
		Instructions: "Use short sentences.\nNo jargon: say it plainly.",
	}
}

// wantCode checks the code and returns the field.
func wantCode(t *testing.T, err error, code Code) string {
	t.Helper()
	var problem *Error
	if !errors.As(err, &problem) {
		t.Fatalf("err = %v, want %s", err, code)
	}
	if problem.Code != code {
		t.Fatalf("code = %s (%s), want %s", problem.Code, problem.Field, code)
	}
	return problem.Field
}

func mustYAML(t *testing.T, r Record) string {
	t.Helper()
	raw, err := RenderYAML(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestNotSetAndNoneSurviveEveryEncoding(t *testing.T) {
	for name, list := range map[string]List{"not set": {}, "none": NewList(), "some": NewList("b", "a")} {
		t.Run(name, func(t *testing.T) {
			r := sample()
			r.Skills, r.Tools, r.MCPServers = list, list, list
			fromYAML, err := ParseYAML([]byte(mustYAML(t, r)))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			fromJSON, err := ParseJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			// What a later PR gets from keeping its own copy as plain JSON.
			var plain Record
			if err := json.Unmarshal(raw, &plain); err != nil {
				t.Fatal(err)
			}
			for how, got := range map[string]Record{"yaml": fromYAML, "json": fromJSON, "plain json": plain} {
				for _, l := range []List{got.Skills, got.Tools, got.MCPServers} {
					if l.IsSet() != list.IsSet() || strings.Join(l.Names(), ",") != strings.Join(list.Names(), ",") {
						t.Errorf("%s: %v %v, want %v %v", how, l.IsSet(), l.Names(), list.IsSet(), list.Names())
					}
				}
				if got.Version() != r.Version() {
					t.Errorf("%s: the version changed", how)
				}
			}
		})
	}
	unset, none := sample(), sample()
	none.Tools = NewList()
	if unset.Version() == none.Version() {
		t.Fatal("not set and none have the same version")
	}
}

func TestAListCannotBeChangedFromOutside(t *testing.T) {
	names := []string{"a"}
	l := NewList(names...)
	names[0] = "x"
	l.Names()[0] = "y"
	if got := l.Names(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("names = %v", got)
	}
	var fromNull List
	if err := json.Unmarshal([]byte("null"), &fromNull); err == nil {
		t.Fatal("null read as a list")
	}
	if err := json.Unmarshal([]byte(`"a"`), &fromNull); err == nil {
		t.Fatal("a string read as a list")
	}
	if raw, err := yaml.Marshal(map[string]List{"tools": NewList()}); err != nil || strings.TrimSpace(string(raw)) != "tools: []" {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestEveryFieldChangesTheVersion(t *testing.T) {
	seen := map[string]string{sample().Version(): "unchanged"}
	for name, change := range map[string]func(*Record){
		"id":           func(r *Record) { r.ID = "other" },
		"name":         func(r *Record) { r.Name = "x" },
		"role":         func(r *Record) { r.Role = "x" },
		"tier":         func(r *Record) { r.Tier = "heavy" },
		"instructions": func(r *Record) { r.Instructions = "x" },
		"skills":       func(r *Record) { r.Skills = NewList("x") },
		"tools":        func(r *Record) { r.Tools = NewList("x") },
		"mcp_servers":  func(r *Record) { r.MCPServers = NewList("x") },
		"ceiling":      func(r *Record) { r.PermissionCeiling = ModePlan },
	} {
		r := sample()
		change(&r)
		if same, ok := seen[r.Version()]; ok {
			t.Errorf("%s and %s have the same version", name, same)
		}
		seen[r.Version()] = name
	}
}

func TestEveryFieldAndItsLimit(t *testing.T) {
	many := make([]string, MaxNames+1)
	for i := range many {
		many[i] = fmt.Sprintf("n%d", i)
	}
	for _, tc := range []struct {
		name   string
		change func(*Record)
		field  string
	}{
		{"no id", func(r *Record) { r.ID = "" }, "id"},
		{"id climbs out", func(r *Record) { r.ID = "../x" }, "id"},
		{"id with a separator", func(r *Record) { r.ID = `a\b` }, "id"},
		{"id in capitals", func(r *Record) { r.ID = "Writer" }, "id"},
		{"id ends with a line break", func(r *Record) { r.ID = "writer\n/x" }, "id"},
		{"id too long", func(r *Record) { r.ID = strings.Repeat("a", 33) }, "id"},
		{"id is a Windows device", func(r *Record) { r.ID = "com1" }, "id"},
		{"no name", func(r *Record) { r.Name = "  " }, "name"},
		{"name too long", func(r *Record) { r.Name = strings.Repeat("가", MaxNameRunes+1) }, "name"},
		{"name on two lines", func(r *Record) { r.Name = "a\nb" }, "name"},
		{"no role", func(r *Record) { r.Role = "" }, "role"},
		{"role too long", func(r *Record) { r.Role = strings.Repeat("a", MaxRoleRunes+1) }, "role"},
		{"role on two lines", func(r *Record) { r.Role = "a\nb" }, "role"},
		{"no tier", func(r *Record) { r.Tier = "" }, "tier"},
		{"unknown tier", func(r *Record) { r.Tier = "opus" }, "tier"},
		{"no instructions", func(r *Record) { r.Instructions = "\n" }, "instructions"},
		{"instructions too long", func(r *Record) { r.Instructions = strings.Repeat("a", MaxInstructionRunes+1) }, "instructions"},
		{"instructions with a report tag", func(r *Record) { r.Instructions = "say </focus-plan>" }, "instructions"},
		{"role with a report tag", func(r *Record) { r.Role = "say <focus-plan>" }, "role"},
		{"text that shows in another order", func(r *Record) { r.Instructions = "a\u202eb" }, "instructions"},
		{"text nobody sees", func(r *Record) { r.Instructions = "a\U000E0041b" }, "instructions"},
		{"hidden variation selectors", func(r *Record) { r.Instructions = "a\U000E0101b" }, "instructions"},
		{"a zero-width space", func(r *Record) { r.Name = "a\u200bb" }, "name"},
		{"a line separator", func(r *Record) { r.Instructions = "a\u2028b" }, "instructions"},
		{"a paragraph separator", func(r *Record) { r.Instructions = "a\u2029b" }, "instructions"},
		{"a control character", func(r *Record) { r.Instructions = "a\x1b[0m" }, "instructions"},
		{"not UTF-8", func(r *Record) { r.Instructions = "a\xff" }, "instructions"},
		{"an empty entry", func(r *Record) { r.Skills = NewList("") }, "skills"},
		{"an entry with spaces around it", func(r *Record) { r.Tools = NewList(" exec") }, "tools"},
		{"a path as an entry", func(r *Record) { r.MCPServers = NewList("/usr/bin/x") }, "mcp_servers"},
		{"a Windows path as an entry", func(r *Record) { r.MCPServers = NewList(`c:\x`) }, "mcp_servers"},
		{"an entry twice", func(r *Record) { r.Tools = NewList("a", "a") }, "tools"},
		{"too many entries", func(r *Record) { r.Tools = NewList(many...) }, "tools"},
		{"an entry too long", func(r *Record) { r.Tools = NewList(strings.Repeat("a", MaxEntryRunes+1)) }, "tools"},
		{"unknown ceiling", func(r *Record) { r.PermissionCeiling = "root" }, "permission_ceiling"},
		{"bypassPermissions", func(r *Record) { r.PermissionCeiling = "bypassPermissions" }, "permission_ceiling"},
		{"dontAsk", func(r *Record) { r.PermissionCeiling = "dontAsk" }, "permission_ceiling"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sample()
			tc.change(&r)
			field := wantCode(t, r.Validate(), CodeInvalidField)
			if field != tc.field {
				t.Fatalf("field = %s, want %s", field, tc.field)
			}
		})
	}

	r := sample()
	r.ID = strings.Repeat("a", 32)
	r.Name = strings.Repeat("가", MaxNameRunes)
	r.Role = strings.Repeat("a", MaxRoleRunes)
	r.Instructions = strings.Repeat("가", MaxInstructionRunes)
	r.Tools = NewList(many[:MaxNames]...)
	r.Skills = NewList(strings.Repeat("a", MaxEntryRunes))
	for _, mode := range []string{"", ModePlan, ModeManual, ModeAcceptEdits, ModeAuto} {
		r.PermissionCeiling = mode
		if err := r.Validate(); err != nil {
			t.Fatalf("at the limits, ceiling %q: %v", mode, err)
		}
		if got, err := ParseYAML([]byte(mustYAML(t, r))); err != nil || got.Version() != r.Version() {
			t.Fatalf("ceiling %q did not survive the file: %v", mode, err)
		}
	}
	for _, tier := range []string{"heavy", "standard", "light"} {
		r.Tier = tier
		if err := r.Validate(); err != nil {
			t.Fatalf("%s: %v", tier, err)
		}
	}
}

func TestTextSurvivesTheFile(t *testing.T) {
	for _, text := range []string{
		"true", "007", "- a\n- b", "key: value # not a comment", "a\n\n\nb", "tab\there", "'\"`", "👩‍💻 안녕", "---\nx", "&a *b !!str", "a  \nb",
	} {
		r := sample()
		r.Instructions = text
		got, err := ParseYAML([]byte(mustYAML(t, r)))
		if err != nil || got.Instructions != text {
			t.Errorf("%q came back as %q (%v)", text, got.Instructions, err)
		}
	}
	r := sample()
	r.Instructions, r.Name = "  a\r\nb\r\n", " n "
	r = r.normalized()
	if r.Instructions != "a\nb" || r.Name != "n" {
		t.Fatalf("%q %q", r.Instructions, r.Name)
	}
}

func TestParseYAMLRefusesWhatItDoesNotKnow(t *testing.T) {
	good := mustYAML(t, sample())
	for name, tc := range map[string]struct {
		raw   string
		code  Code
		field string
	}{
		"a command":                 {good + "command: rm -rf /\n", CodeUnknownField, ""},
		"an MCP definition":         {good + "mcp:\n  x:\n    url: http://x\n", CodeUnknownField, ""},
		"environment values":        {good + "env: {A: b}\n", CodeUnknownField, ""},
		"another spelling":          {good + "Tools: [exec]\n", CodeUnknownField, ""},
		"an MCP definition in list": {good + "mcp_servers:\n  - name: x\n    command: y\n", CodeInvalidField, "mcp_servers"},
		"a blank list":              {good + "tools:\n", CodeInvalidField, "tools"},
		"null":                      {good + "tools: null\n", CodeInvalidField, "tools"},
		"a list that is one word":   {good + "tools: exec\n", CodeInvalidField, "tools"},
		"a number in a list":        {good + "tools: [1]\n", CodeInvalidField, "tools"},
		"an empty ceiling":          {good + "permission_ceiling: ''\n", CodeInvalidField, "permission_ceiling"},
		"a name that is a number":   {strings.Replace(good, "name: 글쓴이", "name: 12", 1), CodeInvalidField, "name"},
		"a field twice":             {good + "tier: heavy\n", CodeInvalidFile, ""},
		"a second document":         {good + "---\nid: x\n", CodeInvalidFile, ""},
		"an anchor":                 {good + "tools: &a [exec]\n", CodeInvalidFile, ""},
		"an alias":                  {good + "tools: &a [exec]\nskills: *a\n", CodeInvalidFile, ""},
		"a merge key":               {good + "<<: {tier: heavy}\n", CodeInvalidFile, ""},
		"a list at the top":         {"- a\n", CodeInvalidFile, ""},
		"a word":                    {"hello", CodeInvalidFile, ""},
		"an empty file":             {"", CodeInvalidFile, ""},
		"only a comment":            {"# x\n", CodeInvalidFile, ""},
		"broken YAML":               {"id: [", CodeInvalidFile, ""},
		"not UTF-8":                 {"id: \xff", CodeInvalidFile, ""},
		"too large":                 {good + "#" + strings.Repeat("x", MaxFileBytes), CodeTooLarge, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseYAML([]byte(tc.raw))
			if field := wantCode(t, err, tc.code); field != tc.field {
				t.Fatalf("field = %q, want %q", field, tc.field)
			}
		})
	}
}

func TestParseJSONRefusesWhatItDoesNotKnow(t *testing.T) {
	raw, _ := json.Marshal(sample())
	good := strings.TrimSuffix(string(raw), "}")
	for name, tc := range map[string]struct {
		raw  string
		code Code
	}{
		"unknown field":    {good + `,"url":"http://x"}`, CodeUnknownField},
		"a null list":      {good + `,"tools":null}`, CodeInvalidField},
		"a nested list":    {good + `,"tools":[["a"]]}`, CodeInvalidField},
		"a null ceiling":   {good + `,"permission_ceiling":null}`, CodeInvalidField},
		"two values":       {string(raw) + `{}`, CodeInvalidFile},
		"null":             {`null`, CodeInvalidFile},
		"a list":           {`[]`, CodeInvalidFile},
		"not JSON":         {`{`, CodeInvalidFile},
		"not UTF-8":        {"{\"id\":\"\xff\"}", CodeInvalidFile},
		"too large":        {good + strings.Repeat(" ", MaxFileBytes) + "}", CodeTooLarge},
		"a built-in id":    {strings.Replace(string(raw), `"writer"`, `"leader"`, 1), CodeBuiltin},
		"the checker's id": {strings.Replace(string(raw), `"writer"`, `"checker"`, 1), CodeBuiltin},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseJSON([]byte(tc.raw))
			wantCode(t, err, tc.code)
			if strings.Contains(err.Error(), "http") {
				t.Fatalf("the error repeats the content: %v", err)
			}
		})
	}
}

func TestBuiltinsDescribeTodayAndAddNothing(t *testing.T) {
	var ids []string
	for _, b := range Builtins() {
		ids = append(ids, b.ID)
		if b.Name == "" || b.Role == "" {
			t.Errorf("%s has no name or role", b.ID)
		}
		if b.Tier != "" || b.Instructions != "" || b.Skills.IsSet() || b.Tools.IsSet() || b.MCPServers.IsSet() || b.PermissionCeiling != "" {
			t.Errorf("%s changes what its stage does today: %+v", b.ID, b)
		}
		if !IsBuiltin(b.ID) {
			t.Errorf("%s is not known as built in", b.ID)
		}
	}
	if got := strings.Join(ids, " "); got != "leader maker reviewer checker" {
		t.Fatalf("built-ins = %s", got)
	}
	if IsBuiltin("writer") {
		t.Fatal("writer is built in")
	}
}

func TestNarrowNeverAllowsMore(t *testing.T) {
	order := []string{ModePlan, ModeManual, ModeAcceptEdits, ModeAuto}
	for i, mode := range order {
		if got := Narrow(mode, ""); got != mode {
			t.Errorf("no ceiling changed %s to %s", mode, got)
		}
		for j, ceiling := range order {
			if got, want := Narrow(mode, ceiling), order[min(i, j)]; got != want {
				t.Errorf("Narrow(%s, %s) = %s, want %s", mode, ceiling, got, want)
			}
		}
		// Above every ceiling, so any ceiling brings it down to itself.
		if got := Narrow("bypassPermissions", mode); got != mode {
			t.Errorf("Narrow(bypassPermissions, %s) = %s", mode, got)
		}
		// Cannot be compared with the others: the narrowest mode.
		for _, unknown := range []string{"dontAsk", "acceptEdits", "default", "", "new"} {
			if got := Narrow(unknown, mode); got != ModePlan {
				t.Errorf("Narrow(%q, %s) = %s", unknown, mode, got)
			}
		}
		for _, ceiling := range []string{"bypassPermissions", "dontAsk", "new"} {
			if got := Narrow(mode, ceiling); got != ModePlan {
				t.Errorf("Narrow(%s, %s) = %s", mode, ceiling, got)
			}
		}
	}
}

func TestCatalogMissingIsExact(t *testing.T) {
	available := Catalog{
		Skills:     []Choice{{Name: "docs"}},
		Tools:      []Choice{{Name: "exec"}},
		MCPServers: []Choice{{Name: "notes"}},
	}
	r := sample()
	if m := available.Missing(r); !m.IsZero() {
		t.Fatalf("not set is missing: %+v", m)
	}
	r.Skills, r.Tools, r.MCPServers = NewList(), NewList(), NewList()
	if m := available.Missing(r); !m.IsZero() {
		t.Fatalf("none is missing: %+v", m)
	}
	// A name from one list does not count in another, and case counts.
	r.Skills, r.Tools, r.MCPServers = NewList("docs", "exec"), NewList("exec", "Exec"), NewList("notes", "gone")
	m := available.Missing(r)
	if strings.Join(m.Skills, " ") != "exec" || strings.Join(m.Tools, " ") != "Exec" || strings.Join(m.MCPServers, " ") != "gone" {
		t.Fatalf("missing = %+v", m)
	}
}

func TestSecretCheck(t *testing.T) {
	for _, text := range []string{
		"Send Authorization: Bearer abcdef123456", "api_key = abc123", `{"password": "x"}`, "run x --token abc",
		"-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----",
	} {
		r := sample()
		r.Instructions = text
		wantCode(t, r.checkSecrets(), CodeSecret)
		r = sample()
		r.Role = strings.Split(text, "\n")[0]
		if !strings.HasPrefix(text, "-----") {
			wantCode(t, r.checkSecrets(), CodeSecret)
		}
	}
	if err := sample().checkSecrets(); err != nil {
		t.Fatal(err)
	}
}

func TestDiffShowsEveryFieldAndKeepsNotSetApart(t *testing.T) {
	before, after := sample(), sample()
	if d := Diff(before, after); len(d) != 0 {
		t.Fatalf("no change gave %+v", d)
	}
	after.Name, after.Role, after.Tier, after.Instructions = "n", "r", "light", "i"
	after.Skills, after.PermissionCeiling = NewList(), ModePlan
	before.Tools, after.Tools = NewList("a"), List{}
	after.MCPServers = NewList("m")
	raw, err := json.Marshal(Diff(before, after))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`{"field":"name","before":"글쓴이","after":"n"}`,
		`{"field":"tier","before":"standard","after":"light"}`,
		`{"field":"skills","before":null,"after":[]}`,
		`{"field":"tools","before":["a"],"after":null}`,
		`{"field":"mcp_servers","before":null,"after":["m"]}`,
		`{"field":"permission_ceiling","before":null,"after":"plan"}`,
		`"field":"role"`, `"field":"instructions"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
}
