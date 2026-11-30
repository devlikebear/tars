// Package bots keeps the bots a person adds
// (docs/decisions/vibe-coder-identity.md §5 and its 2026-11-29 amendment):
// small text records, what a person approved, and drafting a record from a
// description. It does not run bots. Nothing here enforces a record's lists,
// tier or ceiling; later changes do.
//
// Records are <workspace>/bots/<id>.yaml. They are never read from a
// repository or its .tars/ folder. A record only names skills, tools and MCP
// servers that are already configured. It has no field for a command, a
// path, a URL, an MCP definition, an environment value or a credential, and
// a file with any other field is refused. Instructions are free text, so
// they can still mention any of these.
//
// What a person approved is kept apart from the records, as a full copy in
// <workspace>/_shared/bots/approvals.json. Resolve gives out a bot only when
// its file still says the same.
//
// This is not a security boundary. It catches accidents and simple edits.
// The team runs as the same macOS user, so it can also change the approved
// copies, or call the API as a local program (one can send any header a
// browser would). Only isolation by the operating system would stop that.
package bots
