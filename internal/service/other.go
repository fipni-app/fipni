//go:build !linux && !darwin && !windows

package service

// OwnUser cannot be had on this system yet.
func OwnUser() (Service, error) { return nil, ErrNotHere }

// JustMe cannot be had on this system yet.
func JustMe(getenv func(string) string) (Service, error) { return nil, ErrNotHere }
