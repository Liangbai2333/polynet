// Package privilege tells whether this process may change the system.
package privilege

// Full reports whether the process has the rights that installing Polynet and
// running its service take: root, or on Windows an administrator's rights in
// full, which a program has when it was started as administrator or by the
// system. An administrator's other programs do not have them.
func Full() bool { return full() }

// Command returns how to run a command with these rights, for a message like "Run
// 'sudo polynet install'."
func Command(command string) string { return with(command) }
