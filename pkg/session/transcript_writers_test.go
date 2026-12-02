package session_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// transcriptWriters take a path, so the store cannot refuse a
// focus_private session for them. Each product caller must refuse one
// before it writes.
var transcriptWriters = map[string]bool{
	"AppendMessage": true, "RewriteMessages": true,
	"CompactTranscript": true, "CompactTranscriptWithOptions": true,
}

// approvedTranscriptWriters names every product caller, by file and
// function, with what keeps it out of a private session. A new caller needs
// a check of its own, named here.
var approvedTranscriptWriters = map[string]string{
	"internal/agentruntime/runtime_run_execute.go (*Runtime).appendSessionMessage":                      "the run's CheckSession (checkSessionTurn), at Spawn and at start",
	"internal/tarsserver/handler_chat_context.go prepareChatRunState":                                   "checkChatTurn, before the turn is prepared",
	"internal/tarsserver/handler_chat_execution.go persistChatResult":                                   "checkChatTurn, before the turn",
	"internal/tarsserver/handler_chat_execution.go persistToolCallRecords":                              "checkChatTurn, before the turn",
	"internal/tarsserver/handler_session.go newSessionAPIHandlerFullWithLocalSkillsAndWorkLedger":       "the compact route's checkSessionTurn",
	"internal/tarsserver/helpers_chat.go compactWithMemoryFlush":                                        "each caller's checkSessionTurn or checkChatTurn",
	"internal/tarsserver/helpers_cron.go appendCronSessionMessage":                                      "refusePrivateSession in the function",
	"internal/tarsserver/helpers_initiative_speak.go (*initiativeSpeaker).writeMessage":                 "refusePrivateSession in the function",
	"internal/tarsserver/helpers_pulse_auto_resume.go (*sessionAutoResumeController).runAutoResumeTurn": "pulse's checkSessionTurn, before compaction",
	"internal/tarsserver/telegram_inbound_process.go (*telegramInboundHandler).processMessage":          "Telegram's checkSessionTurn, before compaction",
}

func TestEveryTranscriptWriterIsApproved(t *testing.T) {
	root := filepath.Join("..", "..")
	got := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		// The package itself, and the alias that re-exports it.
		if strings.HasPrefix(relative, "pkg/session/") || relative == "internal/session/alias.go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				ast.Inspect(decl, func(n ast.Node) bool {
					if writerUse(n) {
						t.Errorf("%s uses a transcript writer outside a function", relative)
					}
					return true
				})
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if writerUse(n) {
					got[relative+" "+funcName(fn)] = true
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var added, gone []string
	for k := range got {
		if _, ok := approvedTranscriptWriters[k]; !ok {
			added = append(added, k)
		}
	}
	for k := range approvedTranscriptWriters {
		if !got[k] {
			gone = append(gone, k)
		}
	}
	for k, check := range approvedTranscriptWriters {
		if check == "" || strings.HasPrefix(check, "pending") {
			t.Errorf("%s has no check", k)
		}
	}
	sort.Strings(added)
	sort.Strings(gone)
	if len(added) > 0 || len(gone) > 0 {
		t.Fatalf("transcript writers changed.\nnew (add each, with the check that refuses a private session): %v\ngone: %v", added, gone)
	}
}

// writerUse is a use of session.<writer>, called or not.
func writerUse(n ast.Node) bool {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok || !transcriptWriters[sel.Sel.Name] {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && (pkg.Name == "session" || pkg.Name == "pkgsession")
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	star := ""
	if s, ok := recv.(*ast.StarExpr); ok {
		star, recv = "*", s.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return "(" + star + id.Name + ")." + fn.Name.Name
	}
	return fn.Name.Name
}
