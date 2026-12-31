//go:build !unix

package backupcopy

func sameDevice(string, string) bool { return false }
func diskFull(error) bool            { return false }
func readOnly(error) bool            { return false }
