# Command reference

All commands accept the global flags shown below. Run `mog <command> --help`
for the exact generated schema.

## Global flags

```text
--json --plain --results-only --select FIELDS --concise
--account EMAIL --mailbox EMAIL --tz IANA_ZONE --timeout SECONDS
--immutable-ids --dry-run --force --verbose
--no-write --no-send --no-input --wrap-untrusted
--enable-commands CSV --enable-commands-exact CSV --disable-commands CSV
```

### Timeouts and retries

A timeout means the outcome is unknown: the request may have reached Microsoft
Graph and the message may have been sent. Before retrying a send, reply, or
forward, verify Sent Items, Drafts, or the recipient mailbox. Blindly retrying
can create duplicate mail.

## Authentication and profile

```bash
mog auth login [--enterprise] [--browser] [--scope SCOPE]
mog auth logout [EMAIL]
mog auth status
mog auth accounts
mog whoami
```

## Mail

```bash
mog mail list [-n N] [--folder ID_OR_PATH] [--from EMAIL] [--unread] [--focused|--other]
mog mail get <ID> [--format full|text|html]
mog mail get <ID> --format eml [--out FILE]
mog mail search <KQL>
mog mail batch <ID> [--id ID ...]
mog mail thread <CONVERSATION_ID>
mog mail delta [--token TOKEN]
mog mail send --to EMAIL --subject SUBJECT --body BODY [--html]
mog mail reply <ID> --body BODY [--reply-all] [--html] [--draft] [--cc EMAIL ...] [--bcc EMAIL ...] [--inline CID=PATH ...]
mog mail reply <ID> --body "Thanks" --draft
mog mail reply <ID> --body '<p>Thanks</p>' --html --draft
mog mail reply <ID> --body '<p>Thanks all</p>' --reply-all --html --draft
mog mail reply <ID> --body '<p><img src="cid:steps"></p>' --html --draft --inline steps=steps.png
mog mail forward <ID> --to EMAIL [--cc EMAIL] [--bcc EMAIL] [--comment COMMENT] [--html] [--draft]
mog mail mark <ID> read|unread
mog mail move <ID> ID_OR_PATH [--mailbox EMAIL]
mog mail delete <ID> --force [--mailbox EMAIL]
mog mail attachments <ID> [--save] [--out DIR] [--attachment-id ID]
mog mail folders list                       # traverses visible child folders
mog mail folders create --name NAME [--parent ID_OR_PATH] [--mailbox EMAIL]
mog mail folders rename ID_OR_PATH --name NAME [--mailbox EMAIL]
mog mail folders delete ID_OR_PATH --force [--mailbox EMAIL]
mog mail drafts list|create|send|delete|attach|update
mog mail drafts create --to EMAIL --subject SUBJECT --body '<img src="cid:logo">' --html --inline logo=logo.png
mog mail flag <ID> flagged|complete|notFlagged
mog mail categorize <ID> --categories NAME [-c NAME ...]
mog mail importance <ID> low|normal|high
mog mail ooo get|set|off
mog mail rules list|create|delete
```

`mail list` defaults to the Inbox when `--folder` is omitted. The `mog inbox`
and `mog ls` shortcuts use the same default; pass `--folder` to list another
folder.

`mail folders create`, `rename` and `delete` act in the `--mailbox` mailbox when
one is given, which needs `Mail.ReadWrite.Shared` and Full Access there. Create
makes a top-level folder unless `--parent` names the containing folder:

```bash
mog mail folders create --mailbox shared@example.com --name "11 Nov" --parent "Inbox/2026"
mog mail folders rename "Inbox/2026/11 Nov" --name "11 November" --mailbox shared@example.com
mog mail folders delete "Inbox/2026/11 November" --force --mailbox shared@example.com
```

`--parent` and the folder argument of rename and delete take a folder ID, a
well-known name such as `inbox`, or a slash-separated display-name path, resolved
in the target mailbox the way `mail move` resolves its destination. A single
display name is not a path; use the folder's ID or its full path. A folder name
cannot contain `/`, because such a folder could not be addressed by path
afterwards. Rename and delete refuse the well-known names `inbox`, `archive`,
`deleteditems` and `junkemail`; a folder addressed by its ID is not checked
against them and is left to Graph. `--dry-run` prints the mailbox and the parent
as typed without contacting Graph, so it does not confirm that the parent exists.

`--mailbox EMAIL` applies to every mailbox-scoped command, not only the ones
shown with it above: `mail mark`, `flag`, `categorize`, `importance`, `rules`,
`categories` and `ooo`, the calendar and contact writes, event attachments, and
all of `todo`. Each sends every request to that mailbox, and a dry run names it.
`people search`, `calendar availability` and `calendar find-times` are the
exceptions; they ask on behalf of the signed-in user. Earlier releases ignored
the flag for most of these commands, so if `MOG_MAILBOX` is exported in your
shell, commands such as `mog todo list` or `mog calendar create` that used to
act on your own mailbox now act on that one. Unset it, or pass `--mailbox ""`,
to work in your own mailbox. See
[authentication](authentication.md) for the scope each family needs, and for the
families Microsoft does not document for another mailbox.

`--dry-run` previews every write in these families and sends no write request.
Earlier releases ignored it for `mail mark`, `mail rules delete`, `mail ooo off`,
`calendar update`, `calendar delete`, `calendar respond`, `contacts update` and
`contacts delete`, and performed the write. `mog version --json` lists
`mailbox.dry-run-all-writes-v1` when the installed build previews all of them.

With `--json`, a create command prints the item it created, including its `id`.
With `--dry-run --json` it prints `{"dryRun": true, "action": ..., "mailbox": ...,
"item": {...}}` describing what it would create instead.

To edit an existing draft without sending it:

```bash
mog mail drafts attach <DRAFT_ID> report.pdf --mailbox shared@example.com --json
mog mail drafts update <DRAFT_ID> --cc colleague@example.com --mailbox shared@example.com --json
mog mail drafts update <DRAFT_ID> --bcc= --dry-run --json
mog mail drafts update <DRAFT_ID> --subject "Corrected subject" --mailbox shared@example.com --json
```

`attach` uploads one regular file under 3 MB. `update` replaces only the supplied
To, CC or BCC lists; omit a flag to leave that list unchanged, or pass an empty
string to clear it. `--subject` replaces the subject. `--body` (with `--html` for
HTML) replaces the whole body, which on a reply or forward draft includes the
quoted original Outlook generated. To change only the wording above that history
in a reply draft, create a new one from the original message with
`mail reply --draft`, check it, and then delete the old draft. Without `--body`,
the body and reply history are left unchanged.
Both commands honour `--mailbox`, `--no-write`, `--no-send`, `--dry-run`, `--json`
and `--plain`. They check that the message is a draft before editing. Shared
mailbox edits need `Mail.ReadWrite.Shared` and Full Access. JSON receipts include
`id`, `mailbox` (empty for the signed-in user), and `dryRun`, plus `attachment`
or `recipients`, `subject` and `bodyReplaced`. In update receipts, null means
unchanged and [] means clear.
The new commands are CLI-only; the MCP tool allowlist is unchanged.

`mail drafts send` makes the same check before sending, so passing the ID of a
received or sent message fails with "is not a draft" rather than a Graph
not-found error that reads like a missing send permission.

`mail reply --draft` creates a true threaded Outlook reply or reply-all draft,
including Outlook's quoted history, and returns its draft ID and subject. For
HTML drafts, `mog` inserts the supplied HTML ahead of that generated history
instead of replacing it. Graph writes the quoted `Sent:` line in UTC with a
weekday and seconds; HTML drafts rewrite it in the display time zone (`--tz`,
`MOG_TIMEZONE`, config, or the local zone) in Outlook on the web's
`14 September 2026 08:45` layout. That costs one extra read of the original
message's `sentDateTime`. A `Sent:` line in any other layout is left as Graph
wrote it. It does not send; without `--draft`, replies retain their
immediate-send behavior. Use `--json` for a structured draft response, which
reports the `to`, `cc` and `bcc` lists Outlook returned for the draft.
`mail drafts list --json` reports the same three lists; its table shows To and
CC.

A plain (non-`--html`) reply or forward comment keeps its line breaks. Graph
interprets comments as HTML even when the original message is plain text, so
`mog` escapes the text and writes each line as a `<div>`, each blank line as
`<div><br></div>`, and leading or repeated spaces as `&nbsp;`. This preserves
literal angle brackets and indentation without an extra read of the original.

`--cc` and `--bcc` on `mail reply` add recipients to those Outlook generates for
the reply or reply-all; they do not replace them, and an address already
present is not repeated. A reply that is sent at once with added recipients is
created as a draft, extended, and then sent, so it also needs write access to
the mailbox and is refused under `--no-write`. Immediate HTML replies accept
complete HTML documents with or without added recipients; explicit `--draft`
HTML bodies must still be fragments to insert ahead of the quoted history.

`mail forward --draft` does the same for a forward: Outlook generates the
forwarded original, an HTML comment is inserted ahead of it, and the draft is
left unsent. `--cc` and `--bcc` add recipients to a forward, sent or drafted.

`--inline CID=PATH` is repeatable on `mail reply --html --draft` and
`mail drafts create --html`. Reference every supplied CID in the HTML as
`cid:CID`; CIDs must be unique, files must be images, and each file must be
under 3 MB. Immediate replies, sends, and forwards do not accept `--inline`.

`mail attachments --json` includes `isInline` and `contentId`. Use the content ID
to match an attachment to a `cid:` reference in the HTML body; attachment names
can repeat. Missing content IDs are empty strings. Query attachments directly
when inspecting inline images, even if the message reports `hasAttachments: false`.

An attached email, event or contact (what Outlook creates when a message is
forwarded as an attachment) downloads as its raw MIME: `.eml` for a message,
`.ics` for an event, `.vcf` for a contact. An attachment that is only a link to
a OneDrive or SharePoint file cannot be downloaded. With `--save`, an
attachment that fails is reported on stderr, the rest are still saved, and the
command exits non-zero. With `--json` or `--wrap-untrusted`, `--save` instead
prints one JSON result per attachment (`id`, `name`, and `path` or `error`) and
still exits non-zero after a failure. Under `--wrap-untrusted`, which `mog mcp`
always sets, the sender-chosen name, path and error are marked as untrusted.

`mail get --format eml` writes the whole message as RFC 5322 MIME, unaltered,
to stdout or to `--out FILE`, which is never overwritten. Under
`--wrap-untrusted` (and so under `mog mcp`) or `--json` it requires `--out`,
because raw MIME cannot carry the markers; with `--json` it prints the message
`id` and the saved `path`.

## Calendar

`calendar events` and `calendar view` follow Graph continuation links up to
`--top` events in total. A failed continuation returns an error instead of a
partial list.

```bash
mog calendar events [-d DAYS] [--after DATE] [--before DATE] [--calendar ID]
  [--body-format text|html]
mog calendar view [-d DAYS] [--after DATE] [--before DATE] [--calendar ID]
  [--body-format text|html]
mog calendar get <ID> [--body-format text|html]
mog calendar delta [--token TOKEN]
mog calendar create --subject SUBJECT --start TIME --end TIME
  [--calendar ID] [--location LOCATION] [--attendees EMAIL]
  [--all-day] [--event-timezone IANA_ZONE] [--online-meeting] [--transaction-id ID] [--no-reminder|--reminder-minutes N]
  [--body BODY] [--html]
  [-r daily|weekdays|weekly|monthly|yearly]
mog calendar update <ID> [--subject SUBJECT] [--start TIME] [--end TIME]
  [--location LOCATION|none] [--all-day|--timed] [--event-timezone IANA_ZONE] [--no-reminder|--reminder-minutes N]
  [--body BODY] [--html] [--clear-body]
mog calendar attachments list <EVENT_ID>
mog calendar attachments add <EVENT_ID> <FILE>
mog calendar attachments download <EVENT_ID> <ATTACHMENT_ID> [--out DIR]
mog calendar attachments delete <EVENT_ID> <ATTACHMENT_ID> --force
mog calendar delete <ID> --force
mog calendar respond <ID> accept|decline|tentative
mog calendar calendars
mog calendar availability --emails EMAIL
mog calendar find-times --attendees EMAIL
```

Calendar JSON includes provider synchronization metadata, lifecycle/series
state, structured attendee responses, and structured recurrence when Graph
returns those fields. `createdDateTime` and `lastModifiedDateTime` may be
unavailable on calendar-view endpoints because Graph does not support selecting
them there.

All-day event boundaries must be midnight, with the end date exclusive. Use
`--event-timezone IANA_ZONE` on create or when updating with `--all-day` to send
both boundaries at midnight in that zone. JSON event output includes
`startTimeZone` and `endTimeZone` when Graph returns timezone metadata; these
describe the returned start and end values, which Graph normally returns in UTC
on reads. `originalStartTimeZone` and `originalEndTimeZone` preserve Graph's
original timezone properties when present, including Windows or custom zone
identifiers. Graph describes these as the zones set at creation; do not rely on
them alone to verify a later timezone update. A create response can echo the
requested zone even when a subsequent read differs. In a personal-account test,
Graph returned UTC for both original zones after creating and updating an
all-day event with a named zone. Enterprise behavior may differ.

`--reminder-minutes N` enables a reminder N minutes before the event (0 means
at the start). It cannot be combined with `--no-reminder`, and N must be
nonnegative. Omitting both flags preserves the default on create or the existing
reminder on update. JSON includes `reminderMinutesBeforeStart` when Graph returns it.

`calendar create --body` and `calendar update --body` accept plain text by
default; add `--html` for HTML content. `calendar update --clear-body` removes
caller-authored content. Updates to online meetings preserve the provider's
meeting section and fail if it cannot be identified safely.

Event attachments use separate commands because Graph adds them after the event
exists. Simple uploads must be under 3 MB. Adding an attachment does not itself
send a new invitation; use the normal meeting-update flow when attendees must
receive the attachment.

## Contacts, tasks, and OneDrive

```bash
mog contacts list|search|get|create|update|delete
mog contacts delta [--token TOKEN]
mog todo lists list|create|delete
mog todo list <LIST_ID>
mog todo get <LIST_ID> <TASK_ID>
mog todo create|update|complete|delete
mog todo checklist list|create|toggle|update|delete
mog todo attach list|upload|download|delete
mog todo links list|create|delete
mog drive ls [PATH]
mog drive get <ID>
mog drive search <QUERY>
mog drive upload|download|mkdir|cp|mv|rm|share|versions|info
mog people search <QUERY>
```

## Sync and configuration

```bash
mog changes [--mail-token TOKEN] [--calendar-token TOKEN] [--contacts-token TOKEN]
mog config show|set|reset
mog version --json
```

See [scripting and synchronization](scripting.md) for cursor handling and
safe JSON consumption.
