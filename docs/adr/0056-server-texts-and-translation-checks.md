# ADR 0056: Server texts in the reader's language, stricter translation checks

Status: accepted (2026-12-27)

## Context
The web app words its own texts with `t()` (ADR 0033), but the owner found gaps
on the budget and status screens. Two causes: labels without Turkish letters
("yolunda", "aktif") had skipped `t()` unnoticed, and errors and warnings from
the API were shown in English whatever the language.

## Decision
- The API keeps answering in English (stable for API clients). The web client
  words errors and `warnings` in one place, `web/src/i18n/server.ts`, called
  from `api.ts`; screens show `err.message` as is and tell cases apart by
  `code`, `field` or `raw`.
- `web/src/i18n/server.json` holds every server message (`{1}` = a value) with
  its Turkish text, or `[Turkish, English]` when the raw text is too technical,
  and the label of every input a validation error can name.
- `internal/servertext` reads the Go source and the trigger errors in the
  migrations; its test fails when a message or field is missing, or an entry is
  no longer sent. A text built outside `apperr.*`, `writeError` or an append to
  `…Warnings` gets a `//servertext` comment on its line.
- `npm run i18n` also fails on words that skip `t()`: in JSX, in title /
  placeholder / label attributes, next to a translated label, or with Turkish
  letters anywhere.
- Names the server gives a new organization (roles, billing template, built-in
  holidays) stay Turkish data and are shown in English through `builtin()`, as
  `colName()` does for board columns.
- Server-made CSV / XLSX files take `?lang=en` (`internal/httpapi/labels.go`);
  reset and invite mails follow `app_user.locale`, and an invited user starts
  in the inviter's language.

## Consequences
- A new server message needs its line in `server.json` in the same change.
- What people typed (project and item names, notes) is never translated.
