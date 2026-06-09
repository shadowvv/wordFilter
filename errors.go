package wordfilter

import "errors"

var (
	ErrEmptyWord   = errors.New("empty word")
	ErrWordTooLong = errors.New("word too long (max 50 chars)")
)
