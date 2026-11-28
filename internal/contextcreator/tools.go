package contextcreator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

// Tool is a host tool of a session: its name, the version of its schema, and the schema itself. The factory
// sends the schema to omp and checks every call against it, because omp may not enforce it. A change to a
// schema bumps its Version (a test holds the table), and the versions and hashes of all schemas are part of the
// configuration hash `t12-cc bench-version` prints.
type Tool struct {
	Name        string
	Version     int
	Description string
	Parameters  schema.S
}

// Def is the tool as omp's set_host_tools wants it.
func (t Tool) Def() map[string]any {
	return map[string]any{"name": t.Name, "label": t.Name,
		"description": fmt.Sprintf("%s (schema v%d)", t.Description, t.Version), "parameters": t.Parameters}
}

// Hash is the SHA-256 of the schema in canonical form.
func (t Tool) Hash() string {
	b, err := json.Marshal(t.Parameters)
	if err != nil {
		panic("schema: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Check validates a call's arguments against the schema; the error lists every violation.
func (t Tool) Check(args map[string]any) error {
	vs := schema.Validate(t.Parameters, args)
	if len(vs) == 0 {
		return nil
	}
	return fmt.Errorf("the call does not match the schema of %s (v%d):\n%s", t.Name, t.Version, schema.Message(vs))
}

// schemaViolations are the violations of a call's arguments, structured.
func schemaViolations(t Tool, args map[string]any) []schema.Violation {
	return schema.Validate(t.Parameters, args)
}

// Schema versions of the host tools. Each is bumped, with the table in the tests, when the schema changes.
const (
	contactSchemaVersion  = 5
	testsSchemaVersion    = 1
	verdictsSchemaVersion = 1
	readFileSchemaVersion = 1
	changeSchemaVersion   = 1
)

// MaxOptions is the most options one contact offers.
const MaxOptions = 5

// turnBullet is one bullet a call adds to the map; turnUpdate changes one the map has.
var (
	turnBullet = schema.Object(map[string]any{
		"section": schema.Enum(MapSections...),
		"text":    schema.Text(),
		"tag":     schema.Enum(Tags...),
		"quote":   schema.Described(schema.String(), "for tag said: the person's own words, copied from the brief, an attachment or a reply"),
		"turn":    schema.Described(schema.Int(0), "for tag said: the turn the person said it in (0 is the brief and the attachments)"),
	}, "section", "text", "tag")
	turnUpdate = schema.Object(map[string]any{
		"id":    schema.Described(schema.Text(), "the id of the bullet, as the map shows it"),
		"text":  schema.Text(),
		"tag":   schema.Enum(Tags...),
		"quote": schema.String(),
		"turn":  schema.Int(0),
	}, "id")
	turnGap = schema.Object(map[string]any{
		"id":         schema.Described(schema.String(), "leave out for a new gap; the id of the gap, as the list shows it, to change one"),
		"text":       schema.Text(),
		"tier":       schema.Enum(Tiers...),
		"status":     schema.Enum(GapStatuses...),
		"default":    schema.Described(schema.String(), "tier default-offered: the answer used when the person skips it"),
		"resolution": schema.Described(schema.String(), "when settled: how, in a sentence"),
	})
)

// ContactPersonTool is the Context creator's one answer each turn: what it says to the person, whatever the
// channel (a message, the answer it recommends, the options they may pick), and what it learned (the move, the
// stage, map_delta, gaps). It does not write the change folder; after the person accepts a confirm the spec
// writer does.
var ContactPersonTool = Tool{
	Name: "contact_person", Version: contactSchemaVersion,
	Description: "Contact the person: make this turn's move and say its message, with the answer you recommend and, when it helps, " +
		"up to five options to pick from; and report what you learned: map_delta (bullets added, updated, removed), gaps (new or " +
		"changed), the stage. Call it exactly once. Set confirm_accepted true on the turn that answers your confirm when the person " +
		"accepted it: the factory then has the change folder written. The options of a confirm are the factory's: leave them out. " +
		"The factory refuses the call, saying why, when it breaks a rule.",
	Parameters: schema.Object(map[string]any{
		"move":        schema.Enum(Moves...),
		"message":     schema.Described(schema.Text(), "exactly what the person sees"),
		"recommended": schema.Described(schema.String(), "the answer you recommend, in plain words, so that agreeing is easy"),
		"options":     schema.Described(schema.Array(schema.Text(), MaxOptions), "answers the person may pick, shortest first; not for a confirm"),
		"stage":       schema.Enum(Stages...),
		"map_delta": schema.Object(map[string]any{
			"add":    schema.Array(turnBullet, 0),
			"update": schema.Array(turnUpdate, 0),
			"remove": schema.Array(schema.Text(), 0),
		}),
		"gaps":             schema.Array(turnGap, 0),
		"confirm_accepted": schema.Described(schema.Bool(), "true only when the person is answering your confirm and accepted it"),
	}, "move", "message", "stage"),
}

// ChangeTool is the spec writer's answer: the change folder.
var ChangeTool = Tool{
	Name: "change", Version: changeSchemaVersion,
	Description: "Return the change folder, as a list of files. Call it exactly once; the factory checks the folder and refuses the " +
		"call, saying why, when it fails a check. Do not write map.md: the factory writes it from the map.",
	Parameters: schema.Object(map[string]any{
		"files": schema.NonEmptyArray(schema.Object(map[string]any{
			"path": schema.Text(), "content": schema.String(),
		}, "path", "content")),
	}, "files"),
}

// TestsTool is a builder's answer.
var TestsTool = Tool{
	Name: "tests", Version: testsSchemaVersion,
	Description: "Return the scenarios you would test for every requirement of the change folder. Call it exactly once.",
	Parameters: schema.Object(map[string]any{
		"requirements": schema.Array(schema.Object(map[string]any{
			"requirement": schema.Described(schema.Text(), "the requirement id, R1, R2, ..."),
			"tests": schema.Array(schema.Object(map[string]any{
				"name": schema.String(), "given": schema.String(), "when": schema.String(), "then": schema.String(),
			}, "name", "given", "when", "then"), 0),
		}, "requirement", "tests"), 0),
	}, "requirements"),
}

// VerdictsTool is the comparison's answer.
var VerdictsTool = Tool{
	Name: "verdicts", Version: verdictsSchemaVersion,
	Description: "Return agree or disagree, and why, for every requirement. Call it exactly once.",
	Parameters: schema.Object(map[string]any{
		"requirements": schema.Array(schema.Object(map[string]any{
			"requirement": schema.Text(),
			"verdict":     schema.Enum(Agree, Disagree),
			"reason":      schema.String(),
		}, "requirement", "verdict", "reason"), 0),
	}, "requirements"),
}

// ReadFileTool is the read-only tool of the Context creator that is not an answer: it brings a file of the index
// into the turn. It may be called many times; each call returns at most MaxReadBytes.
var ReadFileTool = Tool{
	Name: "read_file", Version: readFileSchemaVersion,
	Description: fmt.Sprintf("Read a file listed in the <index> of the turn input (an attachment, the project frame, a living spec) or "+
		"transcript.md, the whole conversation. Read-only; at most %d bytes a call: use offset for the rest. Not an answer: call turn to answer.", MaxReadBytes),
	Parameters: schema.Object(map[string]any{
		"path":   schema.Described(schema.Text(), "a path from the <index>"),
		"offset": schema.Described(schema.Int(0), "byte to start at; default 0"),
		"limit":  schema.Described(schema.Int(1), fmt.Sprintf("bytes to read, at most %d; default %d", MaxReadBytes, MaxReadBytes)),
	}, "path"),
}

// Tools lists every host tool, for the configuration hash.
func Tools() []Tool {
	return []Tool{ContactPersonTool, ReadFileTool, ChangeTool, TestsTool, VerdictsTool}
}
