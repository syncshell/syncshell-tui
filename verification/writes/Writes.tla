------------------------------- MODULE Writes -------------------------------
(* How the TUI coordinates its changes to Syncthing: the write slot
   (m.operation), questions, the wait for a restart, forms that save in several
   requests, restoring versions, and leaving. Files are in internal/tui. One
   Update handles one message; requests finish in any order.

   Mistake picks one planted mistake, "none" for the code as it is. Those marked
   "was" are how the code really was before a fix. *)
EXTENDS Naturals, FiniteSets

CONSTANTS N,          \* requests that one form saves with
          MaxStarts,  \* changes the user may start (bound)
          Mistake

\* What holds the slot: startWrite, startBulk, restoreConflictAction and
\* startLocalAction set m.operation.
SlotOps == {"Pause", "Bulk", "Remove", "Restart", "Shutdown", "Conflict",
            "Local", "Unignore"}
Confirmed == {"Remove", "Restart", "Shutdown"}
\* Save and Versions report to their own view, outside the slot.
Msg == [n : SlotOps \cup {"Save", "Versions", "Side"}, g : 0..1]

VARIABLES
    op,       \* m.operation: "" | a slot change | Waiting
    task,     \* m.task
    asks,     \* what the open question is about, "" without one
    restart,  \* m.restart != nil
    newStart, \* Syncthing started again, not yet seen
    gen,      \* m.generation; 1 means that the link has ended
    inflight, \* changes whose answer is still due
    saving, discard,  \* editorState.saving, .discardConfirm
    landed,   \* requests of the last save that Syncthing has taken
    failed,   \* one request of the last save failed
    told,     \* the user was told what of the last save was taken
    ours,     \* the open form does not know a change that it made itself
    left,     \* the user quit
    lost,     \* history: an answer was thrown away without a word
    blamed,   \* history: the user's own change was called somebody else's
    ended,    \* history: an unanswered question disappeared
    unasked,  \* history: something was removed without a yes
    starts

vars == <<op, task, asks, restart, newStart, gen, inflight, saving, discard,
          landed, failed, told, ours, left, lost, blamed, ended, unasked, starts>>
save == <<saving, discard, landed, failed, told, ours>>
wait == <<restart, newStart>>
history == <<left, lost, blamed, ended, unasked>>

Init ==
    /\ op = "" /\ task = "None" /\ asks = "" /\ restart = FALSE
    /\ newStart = FALSE /\ gen = 0 /\ inflight = {} /\ saving = FALSE
    /\ discard = FALSE /\ landed = 0 /\ failed = FALSE /\ told = TRUE
    /\ ours = FALSE /\ left = FALSE /\ lost = FALSE /\ blamed = FALSE
    /\ ended = FALSE /\ unasked = FALSE /\ starts = 0

CanStart == starts < MaxStarts
Send(n) == inflight' = inflight \cup {[n |-> n, g |-> gen]} /\ starts' = starts + 1
Due(n) == \E m \in inflight : m.n = n

------------------------------------------------------------------------------
(* Menus and views: app_input.go updateMainKey, body_notifications.go
   updateNoticeKey, overlay_menu.go updateMenu and dispatchAction *)

\* a and ctrl+p open a menu only while no change runs.
OpenMenu ==
    /\ task = "None" /\ op = "" /\ task' = "Menu"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

\* Enter on a notice opens its menu at any time.
OpenNoticeMenu ==
    /\ task = "None" /\ task' = "NoticeMenu"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

\* A form opens from a menu; also from a notice, beside a running change.
OpenEditor ==
    /\ task \in {"Menu", "NoticeMenu"} /\ task' = "Editor" /\ ours' = FALSE
    /\ saving' = FALSE /\ discard' = FALSE
    /\ UNCHANGED <<op, asks, wait, gen, inflight, landed, failed, told, history,
                   starts>>

OpenVersions ==
    /\ task = "Menu" /\ task' = "Versions"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

OpenIgnored ==
    /\ task = "Menu" /\ task' = "Ignored"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

\* esc leaves a menu, and a view that is not in the middle of a change.
Leave ==
    /\ \/ task \in {"Menu", "NoticeMenu", "Ignored", "VersionsAsk"}
       \/ task = "Versions" /\ (~Due("Versions") \/ Mistake = "LeaveVersions")
    /\ task' = IF task = "VersionsAsk" THEN "Versions" ELSE "None"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

------------------------------------------------------------------------------
(* Changes in the slot: app_writes.go startWrite, startBulk, slotTaken *)

Free == op = "" \/ Mistake = "SecondWrite"

\* p. On this device it stands for all folders.
StartPause ==
    /\ task = "None" /\ Free /\ CanStart
    /\ \E n \in {"Pause", "Bulk"} : op' = n /\ Send(n)
    /\ UNCHANGED <<task, asks, wait, gen, save, history>>

StartFromMenu ==
    /\ task \in {"Menu", "NoticeMenu"} /\ Free /\ CanStart /\ task' = "None"
    /\ \E n \in {"Bulk"} \cup (IF task = "Menu" THEN {"Local"} ELSE {}) :
         op' = n /\ Send(n)
    /\ UNCHANGED <<asks, wait, gen, save, history>>

\* While a change runs, a second one is refused with a note.
RefuseFromMenu ==
    /\ task = "NoticeMenu" /\ op /= "" /\ task' = "None"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

\* overlay_ignored.go unignoreSelected. Was: bound to the view, so that leaving
\* it cancelled the request.
StartUnignore ==
    /\ task = "Ignored" /\ CanStart
    /\ IF Mistake = "UnignoreInView"
       THEN ~Due("Side") /\ Send("Side") /\ UNCHANGED op
       ELSE Free /\ op' = "Unignore" /\ Send("Unignore")
    /\ UNCHANGED <<task, asks, wait, gen, save, history>>

------------------------------------------------------------------------------
(* Questions: overlay_confirm.go askConfirmation, updateConfirm;
   body_conflicts_actions.go confirmConflictRestore, restoreConflictAction *)

Ask ==
    /\ task \in {"Menu", "NoticeMenu"} /\ task' = "Question"
    /\ asks' \in IF task = "Menu" THEN Confirmed \cup {"Conflict"} ELSE {"Restart"}
    /\ UNCHANGED <<op, wait, gen, inflight, save, history, starts>>

\* Planted: a menu entry removes at once.
RemoveUnasked ==
    /\ Mistake = "NoQuestion" /\ task = "Menu" /\ op = "" /\ CanStart
    /\ task' = "None" /\ op' = "Remove" /\ Send("Remove") /\ unasked' = TRUE
    /\ UNCHANGED <<asks, wait, gen, save, left, lost, blamed, ended>>

AnswerNo ==
    /\ task = "Question" /\ task' = "None" /\ asks' = ""
    /\ UNCHANGED <<op, wait, gen, inflight, save, history, starts>>

\* The question stays, busy, until its own answer; a conflict restore goes on
\* without it.
AnswerYes ==
    /\ task = "Question" /\ Free /\ CanStart /\ op' = asks /\ Send(asks)
    /\ IF asks = "Conflict" THEN task' = "None" /\ asks' = ""
                            ELSE task' = "Busy" /\ UNCHANGED asks
    /\ UNCHANGED <<wait, gen, save, history>>

RefuseYes ==
    /\ task = "Question" /\ op /= "" /\ task' = "None" /\ asks' = ""
    /\ UNCHANGED <<op, wait, gen, inflight, save, history, starts>>

------------------------------------------------------------------------------
(* Answers: app_writes.go updateOperation, updateBulk; body_conflicts_actions.go
   updateConflictRestored, updateLocalAction *)

AnswerArrives ==
    \E m \in inflight :
    /\ m.n \in SlotOps /\ inflight' = inflight \ {m}
    /\ IF m.g /= gen
       THEN \* the end of the link was told when it happened
            UNCHANGED <<op, task, asks, wait, gen, lost, ended>>
       ELSE IF m.n /= op
       THEN lost' = TRUE /\ UNCHANGED <<op, task, asks, wait, gen, ended>>
       ELSE \* it closes only the question whose change it is
            /\ LET own == task = "Busy" /\ asks = m.n
                   closes == own \/ (Mistake = "AnyAnswerCloses" /\ task = "Question")
               IN /\ task' = IF closes THEN "None" ELSE task
                  /\ asks' = IF closes THEN "" ELSE asks
                  /\ ended' = (ended \/ (closes /\ ~own))
            /\ \/ \* it worked
                  /\ op' = IF m.n = "Restart" /\ (gen = 0 \/ Mistake = "WaitWithoutLink")
                           THEN "Waiting" ELSE ""
                  /\ restart' = (op' = "Waiting") /\ newStart' = FALSE
                  /\ gen' = IF m.n = "Shutdown" THEN 1 ELSE gen
               \/ \* it failed, and the error is shown
                  op' = "" /\ UNCHANGED <<wait, gen>>
            /\ UNCHANGED lost
    /\ UNCHANGED <<save, left, blamed, unasked, starts>>

------------------------------------------------------------------------------
(* The wait for a restart: app_reload.go updateHydration, expireRestart. Only a
   reload can end it, and none runs once the link has ended. *)

SyncthingStarts ==
    /\ restart /\ ~newStart /\ newStart' = TRUE
    /\ UNCHANGED <<op, task, asks, restart, gen, inflight, save, history, starts>>

SeeNewStart ==
    /\ restart /\ newStart /\ gen = 0
    /\ op' = "" /\ restart' = FALSE /\ newStart' = FALSE
    /\ UNCHANGED <<task, asks, gen, inflight, save, history, starts>>

WaitRunsOut ==
    /\ restart /\ gen = 0 /\ Mistake /= "WaitForever"
    /\ op' = "" /\ restart' = FALSE /\ newStart' = FALSE
    /\ UNCHANGED <<task, asks, gen, inflight, save, history, starts>>

------------------------------------------------------------------------------
(* Forms: editor.go updateEditor; editor_save.go saveEditor, persistEditor,
   updateEditorSaved *)

SaveForm ==
    /\ task = "Editor" /\ ~saving /\ ~discard /\ CanStart
    /\ saving' = TRUE /\ landed' = 0 /\ failed' = FALSE /\ told' = FALSE
    /\ blamed' = (blamed \/ ours) \* checkEditorBaseline finds the own change
    /\ Send("Save")
    /\ UNCHANGED <<op, task, asks, wait, gen, discard, ours, left, lost, ended,
                   unasked>>

RequestLands ==
    /\ Due("Save") /\ saving /\ ~failed /\ landed < N /\ landed' = landed + 1
    /\ UNCHANGED <<op, task, asks, wait, gen, inflight, saving, discard, failed,
                   told, ours, history, starts>>

RequestFails ==
    /\ Due("Save") /\ saving /\ ~failed /\ landed < N /\ failed' = TRUE
    /\ UNCHANGED <<op, task, asks, wait, gen, inflight, saving, discard, landed,
                   told, ours, history, starts>>

KeepsForm == Mistake \in {"PartKeepsForm", "PartSaidButKept"}

SaveArrives ==
    \E m \in inflight :
    /\ m.n = "Save" /\ (landed = N \/ failed \/ ~saving)
    /\ inflight' = inflight \ {m}
    /\ IF task /= "Editor" \/ m.g /= gen
       THEN lost' = (lost \/ m.g = gen)
            /\ UNCHANGED <<op, task, wait, gen, saving, told, ours>>
       ELSE /\ saving' = FALSE /\ UNCHANGED lost
            /\ \/ \* all of it, or part of it: the form closes and says so
                  /\ landed = N \/ (landed > 0 /\ ~KeepsForm)
                  /\ task' = "None" /\ told' = TRUE /\ UNCHANGED ours
                  /\ \/ UNCHANGED <<op, wait, gen>>
                     \/ \* changed access data end the link
                        /\ landed = N /\ gen = 0 /\ gen' = 1 /\ op' = ""
                        /\ IF Mistake = "WaitSurvivesLink" THEN UNCHANGED wait
                           ELSE restart' = FALSE /\ newStart' = FALSE
               \/ \* nothing of it: the form stays with the error
                  /\ landed = 0 \/ (landed < N /\ KeepsForm)
                  /\ told' = (landed = 0 \/ Mistake = "PartSaidButKept")
                  /\ ours' = (landed > 0)
                  /\ UNCHANGED <<op, task, wait, gen>>
    /\ UNCHANGED <<asks, discard, landed, failed, left, blamed, ended, unasked,
                   starts>>

\* esc, q or ctrl+c with unsaved changes; not while it saves.
AskDiscard ==
    /\ task = "Editor" /\ ~discard /\ (~saving \/ Mistake = "DiscardWhileSaving")
    /\ discard' = TRUE
    /\ UNCHANGED <<op, task, asks, wait, gen, inflight, saving, landed, failed,
                   told, ours, history, starts>>

Discard ==
    /\ task = "Editor" /\ discard /\ task' = "None" /\ discard' = FALSE
    /\ saving' = FALSE
    /\ UNCHANGED <<op, asks, wait, gen, inflight, landed, failed, told, ours,
                   history, starts>>

KeepEditing ==
    /\ task = "Editor" /\ discard /\ discard' = FALSE
    /\ UNCHANGED <<op, task, asks, wait, gen, inflight, saving, landed, failed,
                   told, ours, history, starts>>

------------------------------------------------------------------------------
(* Restoring versions: overlay_versions.go updateVersionsKey,
   restoreSelectedVersions, updateVersionsRestored *)

AskVersions ==
    /\ task = "Versions" /\ ~Due("Versions") /\ task' = "VersionsAsk"
    /\ UNCHANGED <<op, asks, wait, gen, inflight, save, history, starts>>

RestoreVersions ==
    /\ task = "VersionsAsk" /\ CanStart /\ task' = "Versions" /\ Send("Versions")
    /\ UNCHANGED <<op, asks, wait, gen, save, history>>

\* An answer to a view that is gone is thrown away.
ViewAnswerArrives ==
    \E m \in inflight :
    /\ m.n \in {"Versions", "Side"} /\ inflight' = inflight \ {m}
    /\ LET view == IF m.n = "Versions" THEN "Versions" ELSE "Ignored"
       IN lost' = (lost \/ (m.g = gen /\ task /= view))
    /\ UNCHANGED <<op, task, asks, wait, gen, save, left, blamed, ended, unasked,
                   starts>>

------------------------------------------------------------------------------
(* Leaving: app_input.go updateKey. Quitting cancels every request. *)

Quit ==
    /\ ~(task = "Editor" /\ (saving \/ ~discard))
    /\ ~Due("Versions")
    /\ op /= "Conflict" \/ Mistake = "QuitWhileRestoring"
    /\ left' = TRUE
    /\ UNCHANGED <<op, task, asks, wait, gen, inflight, save, lost, blamed, ended,
                   unasked, starts>>

Next ==
    \/ /\ ~left
       /\ \/ OpenMenu \/ OpenNoticeMenu \/ OpenEditor \/ OpenVersions
          \/ OpenIgnored \/ Leave \/ StartPause \/ StartFromMenu
          \/ RefuseFromMenu \/ StartUnignore \/ Ask \/ RemoveUnasked
          \/ AnswerNo \/ AnswerYes \/ RefuseYes \/ AnswerArrives
          \/ SyncthingStarts \/ SeeNewStart \/ WaitRunsOut \/ SaveForm
          \/ RequestLands \/ RequestFails \/ SaveArrives \/ AskDiscard
          \/ Discard \/ KeepEditing \/ AskVersions \/ RestoreVersions
          \/ ViewAnswerArrives \/ Quit
    \/ left /\ UNCHANGED vars

Spec == Init /\ [][Next]_vars

------------------------------------------------------------------------------
(* The rules, numbered as in verification/README.md *)

R1_OneChangeAtATime ==
    Cardinality({m \in inflight : m.n \in SlotOps /\ m.g = gen}) <= 1

R2_EveryAnswerIsSeen == ~lost

\* The spinner names a change that still runs, or the wait.
R2_SpinnerIsTrue ==
    /\ op \in SlotOps => \E m \in inflight : m.n = op /\ m.g = gen
    /\ (op = "Waiting") <=> restart

R3_PartlySavedIsSaid == (landed \in 1..(N - 1) /\ ~Due("Save")) => told

R3_NobodyIsBlamed == ~blamed

R4_QuestionStays ==
    /\ ~ended
    /\ task = "Busy" => op = asks /\ \E m \in inflight : m.n = asks /\ m.g = gen

R5_NothingWithoutAYes == ~unasked

\* Changes of the link as it is now: when the user ends it by changing the
\* access data, the TUI says that the rest is unknown.
R6_NotCutOff ==
    LET runs(n) == [n |-> n, g |-> gen] \in inflight
    IN /\ left => ~(runs("Save") \/ runs("Versions") \/ runs("Conflict"))
       /\ runs("Save") => (task = "Editor" /\ ~discard)
       /\ runs("Versions") => task = "Versions"

\* Something will end the wait: a reload sees the new start, or time runs out.
R9_WaitEnds ==
    restart => ENABLED WaitRunsOut

TypeOK ==
    /\ op \in {"", "Waiting"} \cup SlotOps /\ inflight \subseteq Msg
    /\ task \in {"None", "Menu", "NoticeMenu", "Question", "Busy", "Editor",
                 "Versions", "VersionsAsk", "Ignored"}
    /\ asks \in {""} \cup Confirmed \cup {"Conflict"}
    /\ landed \in 0..N /\ gen \in 0..1
=============================================================================
