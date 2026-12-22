// Copyright 2021 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package core

import (
	"context"
	"time"
)

// EventStore defines operations for working with events.
type EventStore interface {
	// List returns an event list from the datastore.
	List(context.Context) ([]*Event, error)

	// ListByUID returns an event list by the UID.
	ListByUID(context.Context, string) ([]*Event, error)

	// ListByUIDList returns an event list by the UID string list.
	ListByUIDList(context.Context, []string) ([]*Event, error)

	// ListByUIDListWithFilter returns an event list by the UID string list with additional filters.
	ListByUIDListWithFilter(context.Context, []string, Filter) ([]*Event, error)

	// ListByExperiment returns an event list by the namespace, name, or kind.
	ListByExperiment(context context.Context, namespace string, name string, kind string) ([]*Event, error)

	ListByFilter(context.Context, Filter) ([]*Event, error)

	Query(context.Context, EventQuery) (EventResult, error)

	// Find returns an event by ID.
	Find(context.Context, uint) (*Event, error)

	// Create persists a new event to the datastore.
	Create(context.Context, *Event) error

	// DeleteByUID deletes events by the UID.
	DeleteByUID(context.Context, string) error

	// DeleteByUIDList deletes events by the UID string list.
	DeleteByUIDList(context.Context, []string) error

	// DeleteByDuration selete events that exceed duration.
	DeleteByDuration(context.Context, time.Duration) error
}

type Event struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SourceUID *string   `gorm:"size:128;uniqueIndex:event_source_uid,where:source_uid IS NOT NULL" json:"-"`
	ObjectID  string    `gorm:"index:object_id" json:"object_id"`
	CreatedAt time.Time `json:"created_at"`
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Type      string    `json:"type"`
	Reason    string    `json:"reason"`
	Message   string    `gorm:"type:text;size:32768" json:"message"`
}

type EventSort string

const (
	EventSortID        EventSort = "id"
	EventSortObjectID  EventSort = "object_id"
	EventSortNamespace EventSort = "namespace"
	EventSortName      EventSort = "name"
	EventSortKind      EventSort = "kind"
	EventSortCreatedAt EventSort = "created_at"
	EventSortMessage   EventSort = "message"
)

type EventOrder string

const (
	EventOrderAsc  EventOrder = "asc"
	EventOrderDesc EventOrder = "desc"
)

type EventWindow struct {
	Offset int
	Limit  int
}

// EventScope binds each allowed kind to its namespace. An empty namespace
// denotes a cluster-wide grant. Name restricts a single-object timeline.
type EventScope struct {
	Namespace string
	Kinds     []string
	Name      string
}

type EventQuery struct {
	Scopes       []EventScope
	Namespaces   []string
	Names        []string
	Kinds        []string
	ObjectIDs    []string
	Start        *time.Time
	End          *time.Time
	Sort         EventSort
	Order        EventOrder
	Window       *EventWindow
	IncludeTotal bool
}

type EventResult struct {
	Events  []*Event
	HasMore bool
	Total   *int64
}
