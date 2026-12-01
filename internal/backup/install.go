// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"fmt"
	"os"
	"path/filepath"
)

// install publishes the verified stage as data. An empty or missing
// destination is replaced by a rename (which refuses a directory
// populated meanwhile, including by a just-created server lock); a
// populated one, whose server lock the caller holds, is exchanged and its
// previous tree kept (returned). In particular --from may be an admin
// archive in the default <data>/backups directory inside the tree being
// replaced.
func install(stage, data string, populated bool) (string, error) {
	if !populated {
		_, err := os.Lstat(data)
		exists := err == nil
		if err := installEmpty(stage, data, exists); err != nil {
			return "", err
		}
		return "", syncDir(filepath.Dir(data))
	}
	previous, err := replaceLocked(stage, data)
	if err != nil {
		return "", fmt.Errorf("replace %s atomically: %w", data, err)
	}
	return previous, syncDir(filepath.Dir(data))
}
