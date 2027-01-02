/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package loadtest

import "fmt"

var allowedTransitions = map[TaskStatus]map[TaskStatus]bool{
	StatusQueued: {
		StatusPreparing:   true,
		StatusStopped:     true,
		StatusFailed:      true,
		StatusInterrupted: true,
	},
	StatusPreparing: {
		StatusRunning:     true,
		StatusStopping:    true,
		StatusFailed:      true,
		StatusInterrupted: true,
	},
	StatusRunning: {
		StatusFinalizing:  true,
		StatusStopping:    true,
		StatusFailed:      true,
		StatusInterrupted: true,
	},
	StatusStopping: {
		StatusFinalizing:  true,
		StatusFailed:      true,
		StatusInterrupted: true,
	},
	StatusFinalizing: {
		StatusCompleted:   true,
		StatusStopped:     true,
		StatusFailed:      true,
		StatusInterrupted: true,
	},
}

// IsTerminal reports whether the status is a final task state.
func (s TaskStatus) IsTerminal() bool {
	switch s {
	case StatusCompleted, StatusStopped, StatusFailed, StatusInterrupted:
		return true
	default:
		return false
	}
}

// CanStop reports whether a user stop request is valid in this state.
func (s TaskStatus) CanStop() bool {
	switch s {
	case StatusQueued, StatusPreparing, StatusRunning:
		return true
	default:
		return false
	}
}

// IsValid reports whether the status is a known task status.
func (s TaskStatus) IsValid() bool {
	if s.IsTerminal() {
		return true
	}
	_, ok := allowedTransitions[s]
	return ok
}

// CanTransition reports whether moving from -> to is permitted by the task state machine.
func CanTransition(from, to TaskStatus) bool {
	if from == to {
		return from.IsValid() && !from.IsTerminal()
	}
	next, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	return next[to]
}

// Transition validates and applies a state transition on the task.
func Transition(task *Task, to TaskStatus) error {
	if task == nil {
		return fmt.Errorf("task is nil")
	}
	if !CanTransition(task.Status, to) {
		return fmt.Errorf("invalid task state transition: %s -> %s", task.Status, to)
	}
	task.Status = to
	return nil
}

// NonTerminalStatuses returns all statuses that should be recovered as interrupted on Admin restart.
func NonTerminalStatuses() []TaskStatus {
	return []TaskStatus{
		StatusQueued,
		StatusPreparing,
		StatusRunning,
		StatusStopping,
		StatusFinalizing,
	}
}
