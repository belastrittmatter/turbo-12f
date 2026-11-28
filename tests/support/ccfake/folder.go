package ccfake

import "slices"

// Folder is a change folder that passes gates 1 to 3, as the `change.files` argument of the turn tool: two
// capabilities (chat-picker and outbox), one ADDED requirement each. A first run adds project.md. vague
// makes the outbox requirement say "a few messages" where it otherwise says 3.
func Folder(firstRun, vague bool) []any {
	count := "3"
	if vague {
		count = "a few"
	}
	files := map[string]string{
		"proposal.md": `## Why
Reps want chats they untick to stop reaching the CRM.

## What Changes
- Unticking a chat stops new messages from it.
- Messages that were waiting from an unticked chat are dropped and counted.

## Capabilities
- chat-picker: unticking a chat stops its messages
- outbox: waiting messages of unticked chats are dropped and counted

## Impact
The chat picker and the outbox of the desktop app.
`,
		"specs/chat-picker/spec.md": `## ADDED Requirements

### Requirement: Unticking a chat stops new messages
The app SHALL stop sending new messages from a chat as soon as the user unticks it.
**Scope fence:** Messages already sent to a sink stay there.
**Failure:** If the app is offline when the chat is unticked, queued messages from it are dropped, not sent later.
**Visual:** the chat picker screen.

#### Scenario: User unticks a chat with messages waiting
- **GIVEN** the chat "Sales" is ticked
- **WHEN** the user unticks the chat "Sales" while 3 of its messages wait to be sent
- **THEN** those 3 messages are never sent
- **AND** messages from "Sales" that were already sent stay where they are

#### Scenario: User ticks the chat again
- **WHEN** the user ticks the chat "Sales" again
- **THEN** new messages from "Sales" are sent again
`,
		"specs/outbox/spec.md": `## ADDED Requirements

### Requirement: Dropped messages are counted
The app SHALL show how many messages it dropped from unticked chats.
**Scope fence:** Messages that were sent are not counted.
**Failure:** If the count cannot be stored, the app shows 0 dropped and logs the error.

#### Scenario: Dropped messages are shown
- **WHEN** the user unticks a chat with ` + count + ` messages waiting
- **THEN** the outbox shows "3 dropped"
`,
		"map.md": `## Actors
- [said] A sales rep who ticks chats.

## Journeys
- [said] The rep unticks a chat and its messages stop.

## Data
- [assumed] Dropped messages are counted, not kept.

## Rules
- [accepted] Messages already sent stay where they are.

## Screens
- [said] The chat picker.

## Failures
- [open] What happens when the count cannot be stored.

## Limits
- [said] None named.
`,
		"decisions.md": `## Dropped messages are counted, not kept
Problem: what to do with waiting messages of an unticked chat. Options: drop, keep. Choice: drop and count. Reason: the person said nothing may reach the CRM. The person never saw it.
`,
	}
	if firstRun {
		files["project.md"] = `## Goal
Copy chosen chats to the CRM.

## Users
Sales reps.

## Platforms
Windows and macOS desktop.

## Integrations
The CRM.

## Data and privacy
Only ticked chats leave the computer.

## Acceptance
A rep ticks a chat and its messages reach the CRM.

## Hard limits
The CRM accepts 60 requests a minute.
`
	}
	var out []any
	for _, p := range sortedPaths(files) {
		out = append(out, map[string]any{"path": p, "content": files[p]})
	}
	return out
}

func sortedPaths(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
