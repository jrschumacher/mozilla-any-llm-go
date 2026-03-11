package cli

import (
	"os"
	"strings"
)

// CleanEnv returns a copy of os.Environ() with the specified environment variables removed.
// This prevents nested session detection when spawning CLI subprocesses.
func CleanEnv(prefixes []string, exact []string) []string {
	env := os.Environ()
	result := make([]string, 0, len(env))

	exactSet := make(map[string]struct{}, len(exact))
	for _, e := range exact {
		exactSet[e] = struct{}{}
	}

	for _, e := range env {
		key, _, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}

		if _, found := exactSet[key]; found {
			continue
		}

		skip := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}

		result = append(result, e)
	}

	return result
}
