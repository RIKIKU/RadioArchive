# How to put a feature behind "Who can see this?"

A new feature that should be in production but hidden until it's ready goes behind the one mechanism every such feature uses (`SPEC.md` R143, ADR 0082), the same as PagerArchive's. Admins then choose who sees it on **Admin → Features**: Off, Admins, Chosen testers or Everyone. The server enforces it; the web app only follows.

Play on a speaker is the worked example: search the code for `features.Speaker` and `'speaker'`.

## 1. Declare it

Add it to `Declared` in `internal/features/features.go`, with a key constant:

```go
const (
	Speaker = "speaker"
	Stories = "stories" // the new one
)

var Declared = []Feature{
	// ...
	{Key: Stories, Name: "Stories", Description: "Conversations grouped to follow one incident.", Start: Admins},
}
```

- **Key:** short, lower case, never changed. It's in the database, the API and the web app.
- **Name and Description:** what the Features page says. One line, in plain words.
- **Start:** who sees it until an admin chooses. Usually `Admins`; `Off` if it shouldn't show even to admins yet.

Add the key to `FeatureKey` in `web/src/lib/features.ts`.

## 2. Hide its routes

The server decides, on each request: `Gate.Open(ctx, key, who)` for a listener (`account`'s `session.who()`), and `http.NotFound` for anyone it isn't open to, so the route answers exactly as one that doesn't exist. A public route never sees who's asking (P3): put it behind the gate the way the speaker stream is (`server.WithStreamGate`), with the proof in the link (`Gate.LinkFor`, `Gate.LinkOpen`).

## 3. Hide it in the web app

Show its button, menu entry or card only when `featureOpen(account.features, 'stories')`: `GET /api/v1/account` names only the features open to this listener, signed in or not.

## 4. Check it

Cover, at the API, someone it's open to and someone it isn't at each state you rely on: its routes answer as ones that don't exist, `/api/v1/account` doesn't name it. `cmd/radioarchive/features_test.go` is the pattern; `PUT /api/v1/admin/features/{key}` sets any feature's choice. The browser tests that change it are `@live`, and put it back.

## 5. When it's open for good

In a later release, once it's at Everyone and staying there:

1. Take its entry out of `Declared`, its key constant, and its key out of `FeatureKey`.
2. Take out the checks in its routes and the `featureOpen` calls. `go vet` and `npm run check` point at what's left.
3. Take out the checks that it's hidden.

Its setting and testers are deleted when the API next starts, with a line in the log.

## What it isn't for

Lasting settings (a delay, a limit, an on/off an admin will keep using) stay on the feature's own settings page. This is for roll-outs only.
