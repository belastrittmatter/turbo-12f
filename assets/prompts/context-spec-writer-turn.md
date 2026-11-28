# Spec writer turn input (owned prompt, versioned — Factor 2)

Version: 1

<scenario>
<first_run>{{.FirstRun}}</first_run>
<brief>
{{.Brief}}
</brief>
<attachments>
{{.Attachments}}
</attachments>
<project_md>
{{.Project}}
</project_md>
<living_specs>
{{.LivingSpecs}}
</living_specs>
</scenario>

<map>
{{.Map}}
</map>

<decisions>
{{.Decisions}}
</decisions>

<transcript>
{{.Transcript}}</transcript>
{{if .Forced}}
The conversation ran out of turns before the person accepted a summary. Write what the map and the transcript support; whatever is still open goes into `decisions.md` as open.
{{end}}{{if .BuilderGaps}}
<builder_gaps>
{{.BuilderGaps}}
</builder_gaps>
{{end}}{{if .Errors}}
<last_errors>
{{.Errors}}
</last_errors>
{{end}}
How to answer: call the `change` tool exactly once, with every file of the change folder as `{path, content}` (not `map.md`: the factory writes it). If the tool refuses your call, it says why: fix every failure it lists and call it again.
