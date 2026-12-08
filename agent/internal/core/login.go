package core

// LoginStarter is an adapter whose AI has a sign-in command of its own that
// a person answers in a terminal window (#59 decision N). The adapter gives
// the real executable and the argument array; the caller starts it in a
// window of its own, without a shell. The arguments are fixed by the
// adapter: nothing the person or a phone sends is added to them, and no
// option that loosens the AI's permissions is ever among them.
type LoginStarter interface {
	LoginCommand() (exe string, args []string, err error)
}

// Refinder is an adapter that looks for its AI's program again: one
// installed while the agent runs is found without a restart (#89 review).
// Refind reports whether what it found changed.
type Refinder interface {
	Refind() bool
}
