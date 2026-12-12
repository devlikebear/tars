# Decision: A mobile remote for focus mode, across several desktops

Status: proposed
Date: 2026-11-13

## Context

The developer runs TARS on more than one machine — a MacBook, a Mac mini and a Windows desktop — and wants to keep working while away from all of them. Ideas come while moving; today the only way to act on one is to wait until a desk.

What the phone should do, in the developer's words: remotely drive the TARS installed on a desktop, **focus mode only**, start a new focus task or continue one, and switch between desktops.

This fits `product-focus.md`: the focus pipeline and goal mode are the product, and "the `tars-desktop` tray and notifications that surface a pipeline waiting on its developer" are core. A phone that answers a waiting pipeline is the same thing in a pocket. A phone that mirrors the chat workbench, memory or config is not, and is out of scope — the one exception is §8's single chat session per device, added for a quick question away from a pipeline, which is not the workbench (no session list, no history beyond that one session, no tier pin, no memory/config screens).

Facts this record stands on (2026-11-13):

- A focus pipeline is driven by the server: gates, verify exit codes and `gh` probes decide transitions, and goal mode walks the gates with nobody present. A client only shows state and presses buttons.
- Chat turns are detached from the request. Leaving does not stop a turn; `GET /v1/chat/stream?session_id=` replays the running turn from the start. A phone on a train that drops and reconnects loses nothing.
- `POST /v1/focus/pipelines` requires the admin role (`internal/tarsserver/focus_pipeline.go`, "starting a focus task in a folder needs the admin token"), as does turning goal mode on. Gates, cards, findings, Q&A and turning goal mode off take the user role.
- The console calls the API with relative paths and `credentials: 'same-origin'` (`frontend/console/src/lib/api/client.ts`), authenticates browsers with the `tars_session` cookie, and opens `/v1/events/stream` with `EventSource`, which cannot send an `Authorization` header.
- The server sends no CORS headers. The console has a web manifest but no service worker.
- `internal/remoteaccess` (Tailscale serve detection) is frozen (`console-workbench.md`).
- `scripts/windows_test.sh` excludes `internal/tarsserver` as a whole, so the focus driver has never run its tests on Windows.
- Each server's release train sees only that server's pipelines.

## Decision

### 1. A native shell around the console's focus screens

A Capacitor app in `mobile/` (iOS first). Its web bundle is a second Vite entry in `frontend/console` that mounts only the focus screens (`src/components/focus/*`) plus the mobile-only screens below, so focus UI is written once and the desktop console and the phone never drift.

A PWA was rejected for the multi-device case: a PWA and its push subscription belong to one origin, so reaching three servers needs CORS on all of them, a shared VAPID key, and an app that will not open when the desktop that served it is asleep. The shell keeps the device list and tokens in the Keychain and loads its own bundle, so no desktop has to be awake for the app to open.

### 2. The phone joins the desktops; the desktops do not know each other

Each desktop keeps running its own `tars serve` with its own workspace, sessions, pipelines and repositories. Nothing is synchronized between them. The phone holds a device list `{name, base URL, token}` and:

- shows each device's reachability (`/v1/healthz`) and readiness (the facts `tars doctor` already reports: `claude` CLI, `gh` login, Tailscale);
- builds one **waiting on you** inbox by asking every reachable device for its pipelines and pending approvals, labeled by device;
- opens a pipeline on the device that owns it.

"Switching devices" in this record means the phone switching which device it drives. Moving a running pipeline from one device to another is out of scope for the first version: sessions, worktrees and the CLI's upstream session are local to a device. If it is wanted later, the shape is a branch handoff — push the branch on A, open a pipeline from that branch on B — which needs a "start from branch" option that focus creation does not have today.

### 3. Transport: Tailscale only

Every device is reached at its Tailscale serve HTTPS address. No port forwarding, no public endpoint, no relay. `internal/remoteaccess` moves from frozen to maintained, because this feature stands on it.

### 4. A focus device token

Pairing: the desktop console shows a QR code holding the device's base URL and a one-time pairing code; the phone exchanges the code for a **focus device token**. The code is the link `tars-mobile://pair?url=<https base URL>&code=<code>`, so the phone's camera hands it to the app, and the base URL is the device's Tailscale serve address — the console offers no code while serve is off. Tokens are per phone, stored hashed on the desktop, listed and revocable from its console.

The token carries a new role, `focus`, accepted only by:

- the focus pipeline, card, gate, finding, plan-edit and Q&A routes;
- the chat turn and turn-feed routes, for focus pipeline sessions **and**, per §8, the one chat session the token's own device owns;
- a focus event stream (`GET /v1/focus/events`, which names the pipeline that changed and nothing else — the general `/v1/events/stream` carries other sessions' events and stays closed to phones), the chat activity and board reads, and `/v1/ops/approvals/{id}/approve|reject` for focus sessions and the device's own chat session;
- turning goal mode off;
- `POST /v1/remote/chat/session` and `GET /v1/remote/chat/history` (§8).

Creating a pipeline keeps its admin rule for every other caller. For a `focus` token it is allowed only in a folder the desktop's owner has registered for the phone; the phone picks from that list and never sends a free path. This keeps "a phone can make the server run an agent in any folder" off the table.

Requests send `Authorization: Bearer`. The mobile bundle replaces `EventSource` with the `fetch` stream reader the turn feed already uses, so every stream carries the header.

### 5. CORS for the app's origin only

The shell's web view runs on its own origin (`capacitor://localhost` on iOS, `https://localhost` on Android), so its requests to a device are cross-origin. Each device answers CORS for exactly those origins, only on the routes the `focus` role reaches, and only with a bearer token — never a wildcard, never with cookies.

Capacitor's native HTTP (`CapacitorHttp`) is not used for API calls: it returns a whole response at once, so it cannot carry the turn feed or the event stream. (Confirmed 2026-11-14 in the iOS Simulator: the turn feed streams to the app's web view over plain `fetch`, event by event.)

### 6. The idea inbox

Ideas are written on the phone and stored on the phone, so capture works with every desktop asleep or offline. An idea becomes a task when the developer sends it: pick a device, a registered folder and a template. The task runs to its plan and stops at G1, as every focus pipeline already does — the desktop drafts the plan while the developer keeps moving, and approval comes later from the phone or the desk. Goal mode is not turned on from the inbox.

### 7. Notifications: existing channels first

The first version sends no push of its own. A device that has a pipeline waiting (an open gate, an undecided card, a queued approval) alerts through the Telegram channel that already exists, with a link to that pipeline.

The link is the device's own Tailscale HTTPS address and the console's focus path (`https://<device>.<tailnet>.ts.net/console/focus/<session>`), not a `tars-mobile://` URL: Telegram makes only `http(s)` and `tg://` links tappable, in message text and on buttons alike. The phone is on the tailnet, so the link opens the pipeline in the console today; when the app exists it claims these links. Decided with the app (2026-11-15): a hand-off on the console page, not universal links — an app's associated domains are fixed when it is built, and every desktop's tailnet name differs. On an iPhone, a pipeline's page offers **Open in app**, a `tars-mobile://focus?url=<desktop>&session=<pipeline>` link that the app opens on the desktop paired at that address. Without expert mode the console turns the same link into the run's vibe project and still offers the app there (2026-11-29). The host in the link also tells the phone which device sent it. Native push needs an APNs relay holding an Apple key — the first hosted part TARS would have — and is decided after phase 1 shows the app is used.

### 8. A device chat session, not the workbench

> **Replaced by focus chats (2026-12-11).** The app's chat is now a focus chat (`focus-first-autonomy.md` §10): any number per desk, listed on the board, reachable from the phone and the desk alike. The one-per-device sessions described below were moved into focus chats once at server start (`created_by: phone`, the device id kept, permission mode left as it was), and `/v1/remote/chat/*` stays for older apps — a session it creates is recorded as a focus chat too. The rest of this section is kept as the record of the first design.

The developer wants a plain question answered from the phone without opening a focus task for it (2026-11-18). This is one chat session per paired device, not the chat workbench: no session list, no switching sessions, no history beyond that one session, no tier pin, no memory or config screens.

- **One session per device, server-chosen.** `POST /v1/remote/chat/session` returns the device's session, creating it on first use (title `Phone · <device name>`, permission mode `manual`/Ask) and recording the mapping in `<workspace>/auth/device-chats.json` (device id → session id). If that session was deleted or auto-archived past recovery, the server makes a new one and updates the mapping — the phone never names a session id. This is not the main session: it is never `kind: main`, so it never receives initiative's greet/check-in traffic or CASE's hidden-worker turns, and auto-archive/auto-delete (`runtime.session.auto_archive_days`/`auto_delete_days`) applies to it exactly as to any other non-main session.
- **Scope, not a new rule shape.** `focusEndpointRules` already lists the chat turn, turn-feed, cancel, permission-answer and activity routes for `focus` tokens; §4's wording above extends what *session* those routes may name, from "a focus pipeline session" to "a focus pipeline session or the token's own device-chat session." The handler-level check (`internal/tarsserver/focus_device_scope.go`) is what enforces this, same as it already does for pipelines — the endpoint table cannot, because the session lives in the request body or query, not the path.
- **Device identity has to reach the handler.** Today `DeviceTokenResolver` tells the auth layer a bearer resolves to role `focus` and nothing else — enough to admit the request, not enough to know *whose* chat session it may touch. It now also returns the device id, carried on the request context, so the scope check can compare "the session this request names" against "the session this device owns" instead of just "is this role focus."
- **Same hard limits as a pipeline session.** No tier pin, no `allow_always` or plan-mode permission answers, native high-risk tools filtered the same way a pipeline turn's `focus` role already filters them. Ask is the permission mode and stays Ask — the phone is never offered Accept Edits or Plan for this session, because nobody is at a desk to have pre-approved it.
- **Not the workbench, concretely:** the app's Chat tab shows exactly this one session's messages, an input box and a stop button — no new-session button, no session switcher, no tier UI, no memory search, no slash commands beyond what a plain turn needs. Revoking the device's pairing stops access to its chat session along with everything else in §4; the session itself is not deleted by revocation.

## Consequences

- One repository worked on from two desktops splits the release train. The release train runs on one home device per repository; the others merge but do not release.
- Windows is the least verified host for focus mode. Phase 1 runs the focus driver on the Windows desktop for real before the app is offered for it.
- A device that sleeps is unreachable. The phone says so plainly. Decided 2026-11-15: the server, not the desktop shell, keeps the desktop awake — the server is what must answer, and it runs under launchd without the shell. It is the owner's choice in the Phones card (off unless set) and holds only while a phone is paired and the computer is on AC power (macOS `caffeinate -s`, tied to the server's process). The display still sleeps; other systems are not supported yet.
- New server code that needs no chat internals (pairing, device tokens, the registered folder list, CORS) goes in a new `internal/` package, classified in `internal/architecture/layers.go`, not in `internal/tarsserver`.
- `pkg/` is untouched unless the token role has to cross it; if it does, `make api-snapshot` in the same change.

## Open decisions

1. Whether a `focus` token may turn goal mode **on**. Proposed: no in the first version.
2. Android in phase 1 or later. Proposed: later; the shell makes it a build target, not a rewrite.
3. Whether the Telegram alert stays after native push exists. *(2026-11-29: the owner kept the Telegram alert and postponed native push. Apple requires the sending key to stay private, so it cannot ship inside TARS. Push for everyone who uses the public app would need a relay server that the owner runs; a key kept only on the owner's Mac would cover only their own devices.)*

## Phases

1. **Server**: pairing, `focus` device tokens, registered folders, CORS, deep-link alerts; `remoteaccess` back to maintained. Prove the turn feed streams in an iOS web view over Tailscale.
2. **App**: device list and readiness, the waiting-on-you inbox, focus screens per device, the idea inbox.
3. **Measure** how often gates are answered from the phone; decide native push and Android from that. Each gate and card answer records whether it came from a phone, the desk or goal mode (from 2026-11-14 on); `GET /v1/focus/answer-report` and the Phones card read the counts.
