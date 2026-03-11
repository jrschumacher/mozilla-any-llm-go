package cli

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCleanEnv_RemovesByPrefix(t *testing.T) {
	os.Setenv("TEST_CLEAN_PREFIX_VAR", "value")
	defer os.Unsetenv("TEST_CLEAN_PREFIX_VAR")

	env := CleanEnv([]string{"TEST_CLEAN_PREFIX_"}, nil)

	for _, e := range env {
		assert.NotContains(t, e, "TEST_CLEAN_PREFIX_VAR")
	}
}

func TestCleanEnv_RemovesByExact(t *testing.T) {
	os.Setenv("TEST_CLEAN_EXACT", "value")
	defer os.Unsetenv("TEST_CLEAN_EXACT")

	env := CleanEnv(nil, []string{"TEST_CLEAN_EXACT"})

	for _, e := range env {
		assert.NotContains(t, e, "TEST_CLEAN_EXACT=")
	}
}

func TestCleanEnv_PreservesOtherVars(t *testing.T) {
	os.Setenv("TEST_CLEAN_KEEP", "keep_this")
	defer os.Unsetenv("TEST_CLEAN_KEEP")

	env := CleanEnv([]string{"REMOVE_"}, []string{"ALSO_REMOVE"})

	found := false
	for _, e := range env {
		if e == "TEST_CLEAN_KEEP=keep_this" {
			found = true
		}
	}
	assert.True(t, found, "Expected TEST_CLEAN_KEEP to be preserved")
}
