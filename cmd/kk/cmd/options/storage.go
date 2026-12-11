/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/

package options

import (
	"fmt"

	"github.com/spf13/cobra"
)

const implicitLocalStorage = "default"

// AddLocalStorageFlag preserves the old bare/boolean forms while allowing a
// storage type. The space-separated form is resolved after pflag parsing.
func AddLocalStorageFlag(cmd *cobra.Command, value *string) {
	cmd.Flags().StringVar(value, "with-local-storage", "", "Deploy storage: local (default) or ceph")
	cmd.Flags().Lookup("with-local-storage").NoOptDefVal = implicitLocalStorage
}

// ResolveLocalStorage consumes a storage type left as a positional argument by
// pflag. Other positional arguments are preserved for the caller.
func ResolveLocalStorage(cmd *cobra.Command, value string, args []string) (string, []string, error) {
	if !cmd.Flags().Changed("with-local-storage") {
		return "", args, nil
	}
	if value == implicitLocalStorage {
		value = "local"
		for i, arg := range args {
			if arg == "local" || arg == "ceph" {
				value = arg
				args = append(append([]string{}, args[:i]...), args[i+1:]...)
				break
			}
		}
	}
	switch value {
	case "local", "true":
		return "local", args, nil
	case "false":
		return "disabled", args, nil
	case "ceph":
		return "ceph", args, nil
	default:
		return "", args, fmt.Errorf("invalid --with-local-storage value %q: choose local or ceph", value)
	}
}
