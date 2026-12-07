//go:build !windows

package editorpath

// remoteDrive: elsewhere a network mount looks like any folder;
// the receiving editor opens the path through its normal local open.
func remoteDrive(string) bool { return false }
