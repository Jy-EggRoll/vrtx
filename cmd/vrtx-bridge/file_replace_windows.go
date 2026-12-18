//go:build windows

package main

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

func replaceFile(source, target string) error {
	sourcePtr, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		lastErr = windows.MoveFileEx(
			sourcePtr,
			targetPtr,
			windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH,
		)
		if lastErr == nil {
			return nil
		}
		if !errors.Is(lastErr, windows.ERROR_SHARING_VIOLATION) &&
			!errors.Is(lastErr, windows.ERROR_ACCESS_DENIED) &&
			!errors.Is(lastErr, windows.ERROR_LOCK_VIOLATION) {
			return lastErr
		}
		time.Sleep(20 * time.Millisecond)
	}
	return lastErr
}
