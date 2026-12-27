# What the TUI promises

These rules hold for every order of keys, answers and failures. Tests name them
where it helps.

| #   | Rule                                                               |
| --- | ------------------------------------------------------------------ |
| R1  | One tracked change at a time; a second is refused with a reason    |
| R2  | Every change ends with a result that the user sees                 |
| R3  | A partly saved form says what was saved, blames nobody else, and   |
|     | the user can go on from there                                      |
| R4  | A question stays until it is answered; only its own result ends it |
| R5  | Nothing is removed or overwritten without a yes, and the yes hits  |
|     | exactly what the question named                                    |
| R6  | A running save or restore cannot be left or cut off by accident    |
| R7  | No state looks better than what is known: "Loading", "Stale"       |
| R8  | Every view can be left with esc, and a lost connection is retried  |
| R9  | Waiting for a restart ends, with success or with a message         |
| R10 | A newer change made elsewhere is never overwritten                 |

## State machine models

| Model        | Covers                                            | Rules     |
| ------------ | ------------------------------------------------- | --------- |
| `writes`     | changes, questions, forms, restoring, quitting    | R1-R6, R9 |
| `link`       | connecting, reloading, events, retries            | R7, R8    |
| `firststart` | starting a Syncthing that never ran               | R4 R5 R9  |

```sh
go test -tags models ./verification
```

This needs Java 11 or later, takes about ten seconds and fetches TLC once. It
also plants a mistake for every rule and expects the rule to break.
`go test ./...` checks that the described functions did not change since somebody
last compared them with the models. When it says that one changed:

1. Read the function and the model's action that names it. One Update of the TUI
   is one step of the model.
2. If the code still does what the model says, nothing else is needed. Otherwise
   change the model from the code, before running it. A rule changes only when
   the promise to the user changed.
3. Run the models. A broken rule is either a model that no longer matches or a
   bug: repeat its path in a test of `internal/tui` before you decide.
4. New behavior needs a planted mistake that breaks its rule, in the model and in
   the code.
5. `go test ./verification -update` records that model and code were compared.
   Never run it only to make the test pass.

Left out:

- Which item a yes hits (R5), other views, and R10: tests check them.
- What the screen draws. The models know that something is told, random use looks
  whether it can be read.
- What still runs when the user ends the link by changing the access data. The
  TUI says then that it has to be started again.
- Prioritizing a file. It only changes the order of a queue, and leaving the list
  cancels it silently.
- A form may be saved while a pause still runs. R10 protects it.

## Random use

`TestRandomUse` in `internal/tui` uses the TUI at random: keys, clicks, sizes,
pastes, changes made elsewhere, and answers of Syncthing in any order, also
errors. After every step it checks R1 to R10, and that the screen fills the
window and shows no `<nil>` or similar.

```sh
go test -run TestRandomUse ./internal/tui -use 1m
```

It cannot restore a conflict copy, as only a real Syncthing passes the check of
who owns the API. The end-to-end phases do that.

What it finds is shortened and kept in `internal/tui/testdata/random`. Give the
file a name that says what happened. `go test ./...` repeats only these.

## Feature map

`features.toml` lists what the TUI can do, every way there, and the proof.
`TestFeatureMap` reads the menus, keys, clicks and requests from the code and
fails when one is not on the map, when a stage or test it names is gone or never
goes that way, and when a change is proven without asking Syncthing or the disk
what became of it.

```sh
go test -v -run TestFeatureMap ./verification   # -v lists the gaps
```

The stages run in `tests/e2e` against two real Syncthing instances. For class B
the map only knows that a test runs the code, not how well it looks.
