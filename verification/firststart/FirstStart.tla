----------------------------- MODULE FirstStart -----------------------------
(* The first start, when Syncthing never ran: app_first_start.go
   (updateFirstStartKey, updateFirstStart) and internal/launch. *)
EXTENDS Naturals

CONSTANTS Installed, MaxStarts, MaxProbes, Mistake

VARIABLES
    phase,    \* ready | running | failed | missing | connected
    starting, \* the start command runs
    probe,    \* a probe is scheduled or a Connect call runs
    starts,   \* start commands run (each only after s)
    keys,     \* times s was pressed while it could start
    probes    \* probes that found nothing (bound)

vars == <<phase, starting, probe, starts, keys, probes>>

Init ==
    /\ phase = IF Installed THEN "ready" ELSE "missing"
    /\ starting = FALSE /\ probe = FALSE
    /\ starts = 0 /\ keys = 0 /\ probes = 0

\* s starts only from ready or failed: updateFirstStartKey.
PressS ==
    /\ phase \in {"ready", "failed"} \/ (phase = "missing" /\ Mistake = "StartsMissing")
    /\ starts < MaxStarts
    /\ phase' = "running" /\ starting' = TRUE
    /\ starts' = starts + 1 /\ keys' = keys + 1
    /\ UNCHANGED <<probe, probes>>

StartFails ==
    /\ starting /\ starting' = FALSE
    /\ phase' = IF Mistake = "FailureIgnored" THEN phase ELSE "failed"
    /\ UNCHANGED <<probe, starts, keys, probes>>

StartWorks ==
    /\ starting /\ starting' = FALSE /\ probe' = TRUE
    /\ UNCHANGED <<phase, starts, keys, probes>>

\* A probe finds no configuration yet and schedules the next one.
ProbeNothing ==
    /\ probe /\ phase = "running" /\ probes < MaxProbes
    /\ probes' = probes + 1
    /\ UNCHANGED <<phase, starting, probe, starts, keys>>

\* The 30 s run out: "It did not answer in time."
Deadline ==
    /\ probe /\ phase = "running"
    /\ phase' = "failed" /\ probe' = (Mistake = "ProbesAfterFailure")
    /\ UNCHANGED <<starting, starts, keys, probes>>

ProbeFinds ==
    /\ probe /\ phase = "running"
    /\ phase' = "connected" /\ probe' = FALSE
    /\ UNCHANGED <<starting, starts, keys, probes>>

Done ==
    /\ phase \in {"connected", "missing"} \/ starts = MaxStarts
    /\ UNCHANGED vars

\* Planted: it starts without the key.
StartsItself ==
    /\ Mistake = "StartsItself" /\ starts = 0
    /\ starts' = 1 /\ starting' = TRUE /\ UNCHANGED <<phase, probe, keys, probes>>

Next == StartsItself \/ PressS \/ StartFails \/ StartWorks \/ ProbeNothing \/ Deadline
        \/ ProbeFinds \/ Done

Spec == Init /\ [][Next]_vars

\* Syncthing starts only after the key, once per press.
R5_OnlyAfterTheKey == starts <= keys

\* Without Syncthing nothing is ever started.
R5_MissingNeverStarts == Installed \/ starts = 0

\* While starting, something is on its way: the start or a probe.
R9_StartEnds == phase = "running" => (starting \/ probe)

\* Ready and failed offer the key, and nothing old can change them later.
R4_WaitsOnlyForTheUser == phase \in {"ready", "failed"} => (~starting /\ ~probe)
=============================================================================
