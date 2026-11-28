# Context creator turn input (owned prompt, versioned — Factor 2)

Version: 5

<scenario>
<first_run>{{.FirstRun}}</first_run>
<brief>
{{.Brief}}
</brief>
<index>
{{.Index}}
</index>
</scenario>

<map>
{{.Map}}
</map>

<gaps>
{{if .Gaps}}{{.Gaps}}{{else}}(none open){{end}}
</gaps>

<transcript>
{{.Transcript}}</transcript>

<turns_left>{{.TurnsLeft}}</turns_left>
{{if .Problems}}
<problems>
{{.Problems}}
</problems>
{{end}}{{if .BuilderGaps}}
<builder_gaps>
{{.BuilderGaps}}
</builder_gaps>
{{end}}{{if .Errors}}
<last_errors>
{{.Errors}}
</last_errors>
{{end}}
{{if eq .TurnsLeft 0}}No turns are left. This is your last message: say goodbye and what the factory will hand over and what is still open. The factory hands over what is known after it; anything still open goes into the map as `open`.{{else}}You have {{.TurnsLeft}} more turn(s) after this one. Make your next move and write its message. Only when the person accepted your `confirm` in words (their latest message answers it), call with `move: confirm` and `confirm_accepted: true`: the factory then has the change folder written. A person who picked the confirm's "yes" option needs no call from you: the factory has already taken it.{{end}}
{{if .BuilderGaps}}
Test writers who saw only the last change folder (never this conversation) would build something visibly different for the requirements in `<builder_gaps>`. Take each gap to the person in plain words, settle it with them, make a short `confirm`, then call with `confirm_accepted` once they accept it.
{{end}}{{if .Errors}}
Your last call was refused, for the reasons in `<last_errors>`. Fix every one of them.
{{end}}
How to answer: you may call `read_file` as often as you need (it only reads); to answer, call the `contact_person` tool exactly once. `move` is the move you make this turn, `message` is exactly what the person sees, `recommended` and `options` are what you offer them with it, `stage` is where the conversation stands, `map_delta` and `gaps` are what changed in the map and the gaps (`<map>` and `<gaps>` show them with their ids), `confirm_accepted` is true only when the person accepted your `confirm`. The person never sees the change folder: the spec writer writes it. If the tool refuses your call, it says why: fix exactly that and call it again.
