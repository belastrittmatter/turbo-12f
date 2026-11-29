import { expect, test } from "vite-plus/test"

import type { EventRow, QuestionEntry } from "@/api/types"
import { detailValue, eventNote, eventTitle, keyMoments, weightOf } from "@/components/evidence/events"
import { decisionKind, decisionsForShortList, decisionsHeadline, factoryHeadline, planHeadline, questionsByUrgency, questionsHeadline, type Decision } from "@/components/evidence/summary"

const question = (id: string, status: string, over: Partial<QuestionEntry> = {}): QuestionEntry => ({ id, asker: "context-creator", text: id, options: [], status, answer: "", ...over })

test("questions: open ones come first and the headline says they wait for you", () => {
  const qs = [question("a", "answered"), question("b", "open"), question("c", "replied")]
  expect(questionsByUrgency(qs).map((x) => x.q.id)).toEqual(["b", "c", "a"])
  expect(questionsHeadline(qs)).toMatchObject({ headline: "1 question waiting for you", attention: "needs-you" })
})

test("questions: all answered, some in the person's own words, some left to the factory", () => {
  const qs = [question("a", "answered"), question("b", "replied"), question("c", "decided")]
  expect(questionsHeadline(qs).headline).toBe("2 questions answered, 1 in your own words, 1 left to the factory")
  expect(questionsHeadline([]).attention).toBe("none")
})

const decision = (id: string, by: string, over: Partial<Decision> = {}): Decision => ({ id, question: id, options: [], choice: "x", reason: "", by, decidedForYou: false, changeable: false, ...over })

test("decisions: told apart by who made them, changeable choices made for you first", () => {
  const ds = [
    decision("team", "factory:analyzer"),
    decision("mine", "person:lan@example.com"),
    decision("fixed", "observer", { decidedForYou: true }),
    decision("open", "factory:context-creator", { decidedForYou: true, changeable: true }),
  ]
  expect(ds.map(decisionKind)).toEqual(["team", "by-you", "for-you", "for-you"])
  expect(decisionsForShortList(ds).map((d) => d.id)).toEqual(["open", "fixed", "mine"])
  expect(decisionsHeadline(ds)).toMatchObject({ headline: "The factory made 2 choices for you; you made 1", sub: "1 choice can still be changed." })
})

test("plan: names the states and marks what needs a person", () => {
  expect(planHeadline([{ state: "Ready to try on the test site" }, { state: "Ready to try on the test site" }], true)).toMatchObject({ headline: "2 parts, all ready", attention: "finished" })
  const mixed = planHeadline([{ state: "Ready to try on the test site" }, { state: "Stuck: needs you" }, { state: "Stuck: needs you" }], true)
  expect(mixed).toMatchObject({ headline: "3 parts: 2 stuck, 1 ready", attention: "failed" })
  expect(planHeadline([], false)).toMatchObject({ headline: "The plan is a draft", attention: "needs-you" })
})

test("factory: roles, retries and what was spent", () => {
  expect(factoryHeadline({ roles: 7, retries: 1, stuck: 0, seconds: 600, usd: 2.5, ran: true })).toMatchObject({ headline: "7 roles ran, 1 retry", sub: "$2.50 spent over 10 min of work." })
  expect(factoryHeadline({ roles: 7, retries: 0, stuck: 2, seconds: 60, usd: 0, ran: true })).toMatchObject({ headline: "7 roles ran, no retries", attention: "failed" })
})

const event = (seq: number, type: string, over: Partial<EventRow> = {}): EventRow => ({ seq, ts: seq, type, lane: "", laneTitle: "", role: "", step: "", text: "", detail: "", ...over })

test("log: problems and retries lead, routine events stay out of the key moments", () => {
  const events = [event(1, "request-opened"), event(2, "session"), event(3, "send-back"), event(4, "problem"), event(5, "role-report"), event(6, "merged"), event(7, "question")]
  expect(keyMoments(events).map((e) => e.seq)).toEqual([4, 3, 1, 6])
  expect(weightOf(event(8, "step-done"))).toBe("detail")
})

test("log: plain titles and the reason behind a problem", () => {
  expect(eventTitle(event(1, "send-back"))).toBe("A result was sent back for a fix")
  expect(eventTitle(event(1, "problem", { text: "Part: stuck, needs you." }))).toBe("Part: stuck, needs you.")
  expect(eventTitle(event(1, "some-new_type"))).toBe("Some new type")
  const detail = "reason=- [blocking] question for a person: why? kind=x"
  expect(detailValue(detail, "reason")).toBe("- [blocking] question for a person: why?")
  expect(eventNote(event(1, "request-blocked", { detail }))).toBe("question for a person: why?")
  expect(eventNote(event(1, "send-back", { detail: "kind=fix-attempt from=qc free=false" }))).toBe("Found by qc.")
})
