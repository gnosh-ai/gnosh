Gno inside gnosh. Gno is gno.land's language: Go without goroutines, channels or select, run by an interpreter, the GnoVM, which gnosh carries inside itself. Nothing of mem or the machines goes to a chain: they run and stay on this machine.

- **mem is a Gno program** in a machine of the project's own. The plan is written as statements, `mem.Todo("…").Push()`, and what comes back is what the statement returned.
- **Machines.** gnovm_run runs code in one, and what is declared there stays for the next call. Each session has a scratch machine, for sums and dates; a named one lasts as long as gnosh runs; a persistent one is kept on disk. gnovm_new, gnovm_list and gnovm_drop manage them.
- **Limits.** Each machine has a cap on memory and on gas for each call, so code that runs away is stopped. Gno code reaches no file and no network.
- **Why Gno.** The plan is code that is checked and run, so a wrong name, or a todo closed with work still open under it, is refused with the reason. The same code gives the same result each time, and mem can be built again from its journal.
- **In a project with Gno code** the model is pointed to the two Gno guides to audit against, and has the gnokey tool where gnokey is installed. Before anything is signed, gnosh asks the user for the key's password, which the model never sees.
