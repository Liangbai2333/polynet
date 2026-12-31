// Package winfirewall adds rules that allow connections to Windows's firewall,
// and removes them. By default the firewall keeps out whatever this computer did
// not ask for.
//
// It uses the firewall's COM interface. The netsh command prints its errors in
// the language of the system, and returns the same exit code if a rule does not
// exist as if it could not remove one.
//
// On other systems the package is empty.
package winfirewall
