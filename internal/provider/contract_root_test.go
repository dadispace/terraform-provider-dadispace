// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func contractRoot(t *testing.T, relative string) string {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve provider source path")
	}
	for candidate := filepath.Dir(source); ; candidate = filepath.Dir(candidate) {
		if fileExists(filepath.Join(candidate, relative)) {
			return candidate
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			t.Fatalf("canonical provider contract %s is unavailable", relative)
		}
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
