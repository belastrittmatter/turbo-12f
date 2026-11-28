---------------------------- MODULE RunChain ----------------------------
(***************************************************************************)
(* Concurrent writers of one run: the run record (runs/<id>.json), the lane *)
(* records (runs/<id>/lanes/<unit>.json) and the hash-chained event log     *)
(* (runs/<id>.events.jsonl).  Every step below is one indivisible file      *)
(* operation or one lock operation of the real code; the code each step     *)
(* mirrors is named next to it.  See ../SKILL.md for the coverage table.    *)
(*                                                                          *)
(* The boolean CONSTANTS are switches.  The value the real code has is the  *)
(* one in core.cfg.  The other value is a "mutant": the same code with one  *)
(* guard taken out (or an old behaviour put back), which must make a        *)
(* property fail.                                                           *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Units,                    \* lanes of the run, e.g. {"U1", "U2"}
    Merging,                  \* the lane the integrator merges (a member of Units)
    MaxLaneCmds,              \* lane commands each lane runs
    LaneTakesRunLock,         \* TRUE: saveWith's lane branch wraps load/save/append in WithRunLock
    OverlayKeepsLanes,        \* only read when OverlayOnlyChanged is FALSE: TRUE if the stale overlay still leaves the lane table alone
    IntegratorRechecksPhase,  \* TRUE: saveWith's integrating branch refuses when the phase moved (runMoved with the start phase)
    LaneRechecksPhase,        \* TRUE: saveWith's lane branch refuses a paused/stopped run under the lock (runMoved with phase "")
    OverlayOnlyChanged,       \* TRUE: integrate applies only the keys it changed (model.ApplyChanges onto the fresh record);
                              \* FALSE: the old overlay of every non-lane key of its stale copy (a mutant)
    Rej,                      \* lane `act` calls that carry a superseded run id: {} or {"R1", "R2"}
    RejectLocksArchive        \* FALSE in the code: RejectSuperseded appends to the archived log under no lock

NONE == "none"
Serial == {"H", "P"}                \* H: pause/stop, P: probe (both hold the run lock for the whole command)
Procs  == Units \cup {"I"} \cup Serial \cup Rej
ASSUME Merging \in Units /\ Units \cap ({"I", "V"} \cup Serial \cup {"R1", "R2"}) = {} /\ Rej \subseteq {"R1", "R2"}

VARIABLES
    run,         \* runs/<id>.json as stored: [phase, rows (lane table), other (integrator-owned keys), probes]
    laneFile,    \* runs/<id>/lanes/<unit>.json: a version counter per lane
    log,         \* runs/<id>.events.jsonl, one element per complete line
    runLock,     \* holder of runs/<id>.lock, or NONE
    laneLock,    \* holder of lanes/<unit>.lock, per unit
    integLock,   \* holder of integration.lock
    pc,          \* where each process is
    mem,         \* the record a process holds in memory (the map it saves and digests)
    mine,        \* the lane record a lane command or integrate holds in memory (its new version)
    snap,        \* the integrator's in-memory copy of the run (h.run in saveWith); its base is the run it loaded, which is the stored run at ISnap
    startPhase,  \* the phase the integrator started in (h.base.phase)
    tail,        \* what AppendEventTo read from the log: [n, h]
    cmds,        \* commands each process has run, bounded
    verifyFailed, \* TRUE once a `t12 verify` would have printed FAIL event-chain
    alog,        \* a superseded run's archived log: runs/<id>.superseded-<ts>.events.jsonl
    archLock     \* a lock the rejecters share; the code has none

vars == <<run, laneFile, log, runLock, laneLock, integLock, pc, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

Phases == {"tdd", "paused"}
Record == [phase : Phases, rows : [Units -> Nat], other : Nat, probes : Nat]

EvType(p) == IF p \in Units THEN "lane" ELSE IF p = "I" THEN "merge" ELSE IF p = "H" THEN "halt" ELSE "probe"

\* hash of an event: a function of every field but itself, so two different events never share one.
EvHash(seq, prev, type, state) == <<seq, prev, type, state>>

Genesis == "genesis"          \* model.GenesisPrev
InitRun == [phase |-> "tdd", rows |-> [u \in Units |-> 0], other |-> 0, probes |-> 0]

Init ==
    /\ run = InitRun
    /\ laneFile = [u \in Units |-> 0]
    /\ log = <<[seq |-> 1, prev |-> Genesis, type |-> "prepared", state |-> InitRun,
                h |-> EvHash(1, Genesis, "prepared", InitRun)]>>     \* prepare.go: the "prepared" event
    /\ runLock = NONE /\ laneLock = [u \in Units |-> NONE] /\ integLock = NONE
    /\ pc = [p \in Procs |-> "idle"]
    /\ mem = [p \in Procs |-> InitRun]
    /\ mine = [p \in Procs |-> 0]
    /\ snap = InitRun
    /\ startPhase = "tdd"
    /\ tail = [p \in Procs |-> [n |-> 0, h |-> Genesis]]
    /\ cmds = [p \in Procs |-> 0]
    /\ verifyFailed = FALSE
    /\ alog = <<[seq |-> 1, prev |-> Genesis, type |-> "prepared", state |-> InitRun, h |-> EvHash(1, Genesis, "prepared", InitRun)]>>
    /\ archLock = NONE

Release(p) ==
    /\ runLock' = IF runLock = p THEN NONE ELSE runLock
    /\ laneLock' = [u \in Units |-> IF laneLock[u] = p THEN NONE ELSE laneLock[u]]
    /\ integLock' = IF integLock = p THEN NONE ELSE integLock

Done(p) == /\ Release(p) /\ pc' = [pc EXCEPT ![p] = "idle"] /\ cmds' = [cmds EXCEPT ![p] = @ + 1]

(* ---- The common tail: model.AppendEventTo ---------------------------- *)
\* os.Stat + ReadEvents + prev := last hash: reads the log as it is now.
AppendRead(p) ==
    /\ pc[p] = "aRead"
    /\ tail' = [tail EXCEPT ![p] = [n |-> Len(log), h |-> IF Len(log) = 0 THEN Genesis ELSE log[Len(log)].h]]
    /\ pc' = [pc EXCEPT ![p] = "aWrite"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, cmds, verifyFailed, alog, archLock>>

\* O_APPEND write of one line: seq = len(events)+1, prev = the hash it read, state_sha = digest of the in-memory record.
AppendWrite(p) ==
    /\ pc[p] = "aWrite"
    /\ LET n == tail[p].n + 1
           prev == tail[p].h
           st == mem[p]
       IN log' = Append(log, [seq |-> n, prev |-> prev, type |-> EvType(p), state |-> st,
                              h |-> EvHash(n, prev, EvType(p), st)])
    /\ pc' = [pc EXCEPT ![p] = "release"]
    /\ UNCHANGED <<run, laneFile, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

\* the deferred unlock of WithRunLock / WithLaneLock / WithIntegrationLock
Unlock(p) ==
    /\ pc[p] = "release"
    /\ Done(p)
    /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>

(* ---- Lane command: cmdEscalateLane / actCall.act -> stepHost.saveWith, lane branch --- *)
LStart(u) ==                                   \* WithLaneLock (model/lanes.go)
    /\ pc[u] = "idle" /\ cmds[u] < MaxLaneCmds /\ laneLock[u] = NONE
    /\ laneLock' = [laneLock EXCEPT ![u] = u]
    /\ pc' = [pc EXCEPT ![u] = "lRead"]
    /\ UNCHANGED <<run, laneFile, log, runLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

\* LoadRun with no run lock, the early "phase is paused: no worker output is accepted" check
\* (lanes.go cmdEscalateLane, act.go act), then the lane's own work on its record.
LRead(u) ==
    /\ pc[u] = "lRead"
    /\ IF run.phase /= "tdd"
         THEN /\ Done(u) /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>
         ELSE /\ mine' = [mine EXCEPT ![u] = laneFile[u] + 1]
              /\ pc' = [pc EXCEPT ![u] = IF LaneTakesRunLock THEN "lLock" ELSE "lLoad"]
              /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

LLock(u) ==                                    \* WithRunLock acquired
    /\ pc[u] = "lLock" /\ runLock = NONE
    /\ runLock' = u
    /\ pc' = [pc EXCEPT ![u] = "lLoad"]
    /\ UNCHANGED <<run, laneFile, log, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

LLockTimeout(u) ==                             \* WithRunLock gives up after 2 s: "run is busy", nothing written
    /\ pc[u] = "lLock" /\ runLock /= NONE
    /\ Done(u)
    /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>

LLoad(u) ==                                    \* fresh, err := model.LoadRun
    /\ pc[u] = "lLoad"
    /\ IF LaneRechecksPhase /\ run.phase /= "tdd"        \* runMoved(fresh, h.run, ""): paused, stopped or local-verified
         THEN /\ Done(u) /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>
         ELSE /\ mem' = [mem EXCEPT ![u] = run]
              /\ pc' = [pc EXCEPT ![u] = "lSync"]
              /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

LSync(u) ==                                    \* model.SyncLaneRow(fresh, h.lane)
    /\ pc[u] = "lSync"
    /\ mem' = [mem EXCEPT ![u].rows[u] = mine[u]]
    /\ pc' = [pc EXCEPT ![u] = "lSaveRun"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

LSaveRun(u) ==                                 \* model.SaveRun (atomic rename)
    /\ pc[u] = "lSaveRun"
    /\ run' = mem[u]
    /\ pc' = [pc EXCEPT ![u] = "lSaveLane"]
    /\ UNCHANGED <<laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

LSaveLane(u) ==                                \* model.SaveLane (atomic rename)
    /\ pc[u] = "lSaveLane"
    /\ laneFile' = [laneFile EXCEPT ![u] = mine[u]]
    /\ pc' = [pc EXCEPT ![u] = "aRead"]
    /\ UNCHANGED <<run, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

(* ---- Integrate: tdd-step --unit -> integrateLane -> Engine.Integrate -> saveWith, integrating branch --- *)
IStart ==                                      \* WithLaneLock around integrateLane (tdd_step.go)
    /\ pc["I"] = "idle" /\ cmds["I"] < 1 /\ laneLock[Merging] = NONE
    /\ laneLock' = [laneLock EXCEPT ![Merging] = "I"]
    /\ pc' = [pc EXCEPT !["I"] = "iInteg"]
    /\ UNCHANGED <<run, laneFile, log, runLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

IInteg ==                                      \* WithIntegrationLock (lanes.go integrateLane)
    /\ pc["I"] = "iInteg" /\ integLock = NONE
    /\ integLock' = "I"
    /\ pc' = [pc EXCEPT !["I"] = "iSnap"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

\* fresh := model.LoadRun with no run lock; host := stepHost{run: fresh, phase: &phase}.
\* Then Engine.Integrate runs the merge and the tests (no run lock), changing its copy.
ISnap ==
    /\ pc["I"] = "iSnap"
    /\ startPhase' = run.phase
    /\ snap' = [run EXCEPT !.other = @ + 1]
    /\ mine' = [mine EXCEPT !["I"] = laneFile[Merging] + 1]
    /\ pc' = [pc EXCEPT !["I"] = IF run.phase = "tdd" THEN "iLock" ELSE "release"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, tail, cmds, verifyFailed, alog, archLock>>

ILock ==                                       \* WithRunLock inside saveWith
    /\ pc["I"] = "iLock" /\ runLock = NONE
    /\ runLock' = "I"
    /\ pc' = [pc EXCEPT !["I"] = "iFresh"]
    /\ UNCHANGED <<run, laneFile, log, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

ILockTimeout ==
    /\ pc["I"] = "iLock" /\ runLock /= NONE
    /\ Done("I")
    /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>

\* fresh := LoadRun; "run moved to X while integrating; nothing was recorded" (lanehost.go)
IFresh ==
    /\ pc["I"] = "iFresh"
    /\ IF IntegratorRechecksPhase /\ run.phase /= startPhase
         THEN /\ Done("I") /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>
         ELSE /\ mem' = [mem EXCEPT !["I"] = run]
              /\ pc' = [pc EXCEPT !["I"] = "iOverlay"]
              /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

\* model.ApplyChanges(fresh, h.base.run, h.run): only the keys the integrator changed (here: "other") are
\* carried onto the fresh record, then SyncLaneRow.  The FALSE branch is the old overlay of every non-lane
\* key of the stale copy (`laneShared`, removed from the code): a mutant.
IOverlay ==
    /\ pc["I"] = "iOverlay"
    /\ LET fresh == mem["I"]
           copied == IF OverlayOnlyChanged
                       THEN [fresh EXCEPT !.other = snap.other]
                       ELSE [fresh EXCEPT !.phase = snap.phase, !.other = snap.other, !.probes = snap.probes,
                                          !.rows = IF OverlayKeepsLanes THEN fresh.rows ELSE snap.rows]
       IN mem' = [mem EXCEPT !["I"] = [copied EXCEPT !.rows[Merging] = mine["I"]]]
    /\ pc' = [pc EXCEPT !["I"] = "iSaveLane"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

ISaveLane ==                                   \* model.SaveLane for each lane named, before SaveRun
    /\ pc["I"] = "iSaveLane"
    /\ laneFile' = [laneFile EXCEPT ![Merging] = mine["I"]]
    /\ pc' = [pc EXCEPT !["I"] = "iSaveRun"]
    /\ UNCHANGED <<run, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

ISaveRun ==
    /\ pc["I"] = "iSaveRun"
    /\ run' = mem["I"]
    /\ pc' = [pc EXCEPT !["I"] = "aRead"]
    /\ UNCHANGED <<laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

(* ---- Serial commands: runCommand -> WithRunLock for the whole command, then stepHost.Save (default branch) --- *)
XStart(p) ==                                   \* WithRunLock around the whole command (pause.go runCommand, probe.go)
    /\ p \in Serial /\ pc[p] = "idle" /\ cmds[p] < 1 /\ runLock = NONE
    /\ runLock' = p
    /\ pc' = [pc EXCEPT ![p] = "xLoad"]
    /\ UNCHANGED <<run, laneFile, log, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

\* LoadRun, then the command edits its copy: cmdPause moves the phase to "paused" and refuses from a halted
\* phase; cmdProbe stores the probe results in run["probes"].
XLoad(p) ==
    /\ p \in Serial /\ pc[p] = "xLoad"
    /\ IF p = "H" /\ run.phase /= "tdd"
         THEN /\ Done(p) /\ UNCHANGED <<run, laneFile, log, mem, mine, snap, startPhase, tail, verifyFailed, alog, archLock>>
         ELSE /\ mem' = [mem EXCEPT ![p] = IF p = "H" THEN [run EXCEPT !.phase = "paused"]
                                                       ELSE [run EXCEPT !.probes = @ + 1]]
              /\ pc' = [pc EXCEPT ![p] = "xSaveRun"]
              /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

XSaveRun(p) ==
    /\ p \in Serial /\ pc[p] = "xSaveRun"
    /\ run' = mem[p]
    /\ pc' = [pc EXCEPT ![p] = "aRead"]
    /\ UNCHANGED <<laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog, archLock>>

(* ---- Superseded-run rejection: actCall.act -> model.RejectSuperseded -> AppendEventTo(archived log) ---- *)
\* A lane `act --unit` call holds only its lane lock; the archived log of the old run is not that run's
\* lock, nor any lock. The lane lock is per lane, so two rejecters never exclude each other.
RStart(p) ==
    /\ p \in Rej /\ pc[p] = "idle" /\ cmds[p] < 1 /\ (RejectLocksArchive => archLock = NONE)
    /\ archLock' = IF RejectLocksArchive THEN p ELSE archLock
    /\ pc' = [pc EXCEPT ![p] = "rRead"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, alog>>

RRead(p) ==                                    \* AppendEventTo: ReadEvents of the archived log, prev := last hash
    /\ p \in Rej /\ pc[p] = "rRead"
    /\ tail' = [tail EXCEPT ![p] = [n |-> Len(alog), h |-> alog[Len(alog)].h]]
    /\ pc' = [pc EXCEPT ![p] = "rWrite"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, cmds, verifyFailed, alog, archLock>>

RWrite(p) ==                                   \* the O_APPEND write of "worker-output-rejected"
    /\ p \in Rej /\ pc[p] = "rWrite"
    /\ LET n == tail[p].n + 1
           prev == tail[p].h
       IN alog' = Append(alog, [seq |-> n, prev |-> prev, type |-> "rejected", state |-> InitRun,
                                h |-> EvHash(n, prev, "rejected", InitRun)])
    /\ pc' = [pc EXCEPT ![p] = "rDone"]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, cmds, verifyFailed, archLock>>

RDone(p) ==
    /\ p \in Rej /\ pc[p] = "rDone"
    /\ archLock' = IF archLock = p THEN NONE ELSE archLock
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ cmds' = [cmds EXCEPT ![p] = @ + 1]
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, mem, mine, snap, startPhase, tail, verifyFailed, alog>>

(* ---- t12 verify: cmdVerify under WithRunLock, model.VerifyChain ----------- *)
ChainOK(l) ==
    \A i \in 1..Len(l) :
        /\ l[i].seq = i
        /\ l[i].prev = IF i = 1 THEN Genesis ELSE l[i-1].h
        /\ l[i].h = EvHash(l[i].seq, l[i].prev, l[i].type, l[i].state)

Verify ==
    /\ runLock = NONE
    /\ verifyFailed' = (verifyFailed \/ ~(ChainOK(log) /\ log /= <<>> /\ log[Len(log)].state = run))
    /\ UNCHANGED <<run, laneFile, log, runLock, laneLock, integLock, pc, mem, mine, snap, startPhase, tail, cmds, alog, archLock>>

Next ==
    \/ \E p \in Procs : AppendRead(p) \/ AppendWrite(p) \/ Unlock(p)
    \/ \E u \in Units : LStart(u) \/ LRead(u) \/ LLock(u) \/ LLockTimeout(u) \/ LLoad(u)
                        \/ LSync(u) \/ LSaveRun(u) \/ LSaveLane(u)
    \/ IStart \/ IInteg \/ ISnap \/ ILock \/ ILockTimeout \/ IFresh \/ IOverlay \/ ISaveLane \/ ISaveRun
    \/ \E p \in Serial : XStart(p) \/ XLoad(p) \/ XSaveRun(p)
    \/ \E p \in Rej : RStart(p) \/ RRead(p) \/ RWrite(p) \/ RDone(p)
    \/ Verify

Spec == Init /\ [][Next]_vars

(* ---- Properties --------------------------------------------------------- *)
TypeOK == run \in Record /\ \A i \in 1..Len(log) : log[i].state \in Record

\* P1. The log is one unbroken hash chain: seq counts 1..n, each prev is the previous hash, each hash matches.
ChainIntact == ChainOK(log)

\* P2. `t12 verify` never reports a broken chain or a record that differs from the last event.
VerifyClean == ~verifyFailed

\* P3. With nobody writing, the lane table in the run record equals every lane's own record.
LaneRowsMatchFiles == runLock = NONE => \A u \in Units : run.rows[u] = laneFile[u]

\* P4. A run that left phase "tdd" (paused or stopped) does not return to it by an unrelated save.
PhaseSticky == [][run.phase /= "tdd" => run'.phase = run.phase]_vars

\* F1 (finding). No lane command or merge is recorded after the run was halted.
NoWorkAfterHalt ==
    \A i, j \in 1..Len(log) : (i < j /\ log[i].type = "halt") => log[j].type \notin {"lane", "merge"}

\* F2 (finding). With nobody writing, run["probes"] holds the last probe result that was saved.
ProbeCount(l) == Cardinality({i \in 1..Len(l) : l[i].type = "probe"})
NoLostRunWrite == runLock = NONE => run.probes = ProbeCount(log)

\* F3 (finding). The archived log of a superseded run stays one intact chain however many rejections land.
ArchiveChainIntact == ChainOK(alog)

=========================================================================
