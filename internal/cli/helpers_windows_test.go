package cli

import "strings"

const (
	denied            = "Access is denied."
	missing           = "The system cannot find the file specified."
	isDirectory       = "Incorrect function."
	readerGone        = "<nil>, still there, exit code 0\n"
	nextBoot          = "restart"
	notForwardingText = "Not forwarding packets: that needs a daemon running as administrator."
	loginItemsHint    = ""
)

func sudo(command string) string {
	return "'" + command + "' in a terminal opened as administrator"
}

func rootWithSudo(string) string { return "a terminal opened as administrator" }

func socketIn(root string) string {
	return `\\.\pipe\polynet-test` + strings.NewReplacer(`\`, "-", ":", "-", "/", "-").Replace(root)
}
