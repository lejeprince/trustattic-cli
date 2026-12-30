package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShellSetup(t *testing.T) {
	for _, args := range [][]string{{"completion", "zsh"}, {"man"}, {"__complete", "sched"}, {"__completeNoDesc", ""}} {
		require.True(t, shellSetup(args), "%v runs in the setup of a shell", args)
	}
	for _, args := range [][]string{nil, {"schedule", "list"}, {"--version"}} {
		require.False(t, shellSetup(args), "%v", args)
	}
}
