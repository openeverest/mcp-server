// Copyright (C) 2026 The OpenEverest Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package permission

import "fmt"

type Level int

const (
	Read Level = iota
	Operate
	Restore
	Configuration
	Destructive
	Admin
)

func Parse(value string) (Level, error) {
	levels := []Level{Read, Operate, Restore, Configuration, Destructive, Admin}
	for _, level := range levels {
		if value == level.String() {
			return level, nil
		}
	}
	return 0, fmt.Errorf("unknown OpenEverest permission ceiling %q", value)
}

func (l Level) Allows(required Level) bool {
	return l >= required
}

func (l Level) String() string {
	switch l {
	case Read:
		return "read"
	case Operate:
		return "operate"
	case Restore:
		return "restore"
	case Configuration:
		return "configuration"
	case Destructive:
		return "destructive"
	case Admin:
		return "admin"
	default:
		return "unknown"
	}
}
