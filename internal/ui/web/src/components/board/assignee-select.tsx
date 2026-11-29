import type { BoardAssignee } from "@/api/types"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { assigneeView } from "@/lib/board"

const none = "__none__"

export function AssigneeSelect({
  value,
  assignees,
  onChange,
  label,
  disabled,
  className,
}: {
  value: string
  assignees: BoardAssignee[]
  onChange: (id: string) => void
  label: string
  disabled?: boolean
  className?: string
}) {
  const options = assignees.some((a) => a.id === value) || value === "" ? assignees : [...assignees, assigneeView(value, assignees) as BoardAssignee]
  const items = [{ value: none, label: "Unassigned" }, ...options.map((a) => ({ value: a.id, label: a.name }))]
  return (
    <Select value={value === "" ? none : value} onValueChange={(v) => onChange(String(v) === none ? "" : String(v))} items={items} disabled={disabled}>
      <SelectTrigger aria-label={label} className={className}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map((i) => (
          <SelectItem key={i.value} value={i.value}>
            {i.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
