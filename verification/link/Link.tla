-------------------------------- MODULE Link --------------------------------
(* How the TUI stays connected and up to date: app_reload.go (startHydration,
   updateHydration, refreshSoon, scheduleReconcile) and app_events.go
   (updateEvents). The first read comes in four parts, later ones in one. Every
   part, read and poll can fail at any time. "was" marks a planted mistake that
   the code really had. *)
EXTENDS Naturals

CONSTANTS MaxReads, MaxEvents, Mistake

VARIABLES
    link,    \* m.link: down | online | ended
    names,   \* the names are on the screen (m.updatedAt set)
    error,   \* m.linkErr != nil
    loading, \* a read runs
    part,    \* parts of the running read that are still to come
    dirty,   \* m.dirty: another read is wanted after this one
    timer,   \* the pending reload: none | soon | later; a new one replaces it
    due,     \* m.refreshDue: an event asked for a reload that has not started
    poll,    \* the poll for events runs (m.polling)
    behind,  \* an event told of a change that no read has seen yet
    sees,    \* the running read started after that event
    good,    \* history: the last read or poll that ended had worked
    failedFirst, \* history: the first connection failed at least once
    reads, events

vars == <<link, names, error, loading, part, dirty, timer, due, poll, behind,
          sees, good, failedFirst, reads, events>>

Init ==
    /\ link = "down" /\ names = FALSE /\ error = FALSE /\ loading = TRUE
    /\ part = 4 /\ dirty = FALSE /\ timer = "none" /\ due = FALSE /\ poll = FALSE
    /\ behind = FALSE /\ sees = TRUE /\ good = FALSE /\ failedFirst = FALSE
    /\ reads = 1 /\ events = 0

\* startHydration, called while no read runs.
Start ==
    /\ loading' = TRUE /\ part' = (IF names THEN 1 ELSE 4) /\ sees' = TRUE
    /\ reads' = reads + 1 /\ due' = FALSE
    /\ error' = IF names \/ Mistake = "RetryClearsError" THEN FALSE ELSE error

\* The timer, r, or the end of a change starts a read.
StartRead ==
    /\ link /= "ended" /\ ~loading /\ reads < MaxReads
    /\ Start /\ timer' = "none"
    /\ UNCHANGED <<link, names, dirty, poll, behind, good, failedFirst, events>>

\* r or the end of a change while a read runs.
WantAnother ==
    /\ link /= "ended" /\ loading /\ ~dirty /\ dirty' = TRUE
    /\ UNCHANGED <<link, names, error, loading, part, timer, due, poll, behind,
                   sees, good, failedFirst, reads, events>>

PartArrives ==
    /\ link /= "ended" /\ loading /\ part > 1 /\ part' = part - 1
    /\ link' = "online" /\ names' = TRUE /\ error' = FALSE /\ good' = TRUE
    /\ UNCHANGED <<loading, dirty, timer, due, poll, behind, sees, failedFirst,
                   reads, events>>

\* The last part: poll again, plan the next reload, read again if wanted.
ReadEnds ==
    /\ link /= "ended" /\ loading /\ part = 1
    /\ link' = "online" /\ names' = TRUE /\ good' = TRUE
    /\ behind' = (behind /\ ~sees)
    /\ poll' = (poll \/ Mistake /= "PollStops")
    /\ timer' = IF due /\ Mistake /= "LaterReplacesSoon" THEN "soon" ELSE "later"
    /\ IF dirty /\ reads < MaxReads
       THEN Start /\ dirty' = FALSE
       ELSE /\ loading' = FALSE /\ dirty' = FALSE /\ error' = FALSE
            /\ UNCHANGED <<part, sees, reads, due>>
    /\ UNCHANGED <<failedFirst, events>>

\* Any part fails: try again soon.
ReadFails ==
    /\ link /= "ended" /\ loading /\ loading' = FALSE
    /\ link' = "down" /\ error' = TRUE /\ good' = FALSE
    /\ failedFirst' = (failedFirst \/ ~names)
    /\ timer' = IF names \/ Mistake /= "NoFirstRetry" THEN "soon" ELSE timer
    /\ UNCHANGED <<names, part, dirty, due, poll, behind, sees, reads, events>>

\* refreshSoon: an event that needs a reload; at once, or spaced by a timer.
EventNeedsReload ==
    /\ link /= "ended" /\ poll /\ events < MaxEvents /\ events' = events + 1
    /\ behind' = TRUE /\ good' = TRUE
    /\ \/ \* less than two seconds since the last read
          /\ timer' = "soon" /\ due' = TRUE /\ sees' = FALSE
          /\ UNCHANGED <<loading, part, dirty, reads, error>>
       \/ /\ loading /\ dirty' = TRUE /\ sees' = FALSE
          /\ UNCHANGED <<loading, part, timer, due, reads, error>>
       \/ /\ ~loading /\ reads < MaxReads /\ Start /\ timer' = "none"
          /\ UNCHANGED dirty
    /\ UNCHANGED <<link, names, poll, failedFirst>>

PollFails ==
    /\ link /= "ended" /\ poll /\ poll' = FALSE
    /\ link' = IF Mistake = "PollFailsQuietly" THEN link ELSE "down"
    /\ error' = TRUE /\ good' = FALSE
    /\ timer' = "soon"
    /\ UNCHANGED <<names, loading, part, dirty, due, behind, sees, failedFirst,
                   reads, events>>

\* Shut down, or changed access data.
End ==
    /\ names /\ link /= "ended" /\ link' = "ended"
    /\ UNCHANGED <<names, error, loading, part, dirty, timer, due, poll, behind,
                   sees, good, failedFirst, reads, events>>

Next ==
    \/ StartRead \/ WantAnother \/ PartArrives \/ ReadEnds \/ ReadFails
    \/ EventNeedsReload \/ PollFails \/ End
    \/ (link = "ended" \/ reads = MaxReads) /\ UNCHANGED vars

Spec == Init /\ [][Next]_vars

------------------------------------------------------------------------------
\* "Connected" stands on the screen only while the last answer was good.
R7_OnlineIsTrue == link = "online" => good

\* A change that Syncthing reported is read soon, not with the next routine
\* reload half a minute later.
R7_ChangesShowSoon ==
    (behind /\ link /= "ended" /\ reads < MaxReads) =>
        \/ timer = "soon"
        \/ loading /\ (sees \/ dirty \/ due)

\* Without the user something always brings the next try.
R8_KeepsTrying ==
    link = "ended" \/ loading \/ timer /= "none" \/ reads = MaxReads

\* Events are listened to again after every good read.
R8_ListensAgain ==
    (link = "online" /\ ~loading) => poll

\* Before the first connection the failure stays on the screen during a retry.
R8_NoFlicker == (failedFirst /\ ~names) => error

TypeOK ==
    /\ link \in {"down", "online", "ended"} /\ part \in 1..4
    /\ timer \in {"none", "soon", "later"}
=============================================================================
