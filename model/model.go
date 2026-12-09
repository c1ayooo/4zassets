// Package model provides the asset entity model: six closed entity types with
// normalization, dedup keys and parent-child relations, all pure functions.
//
// Callers hand in raw information only (domain, address, port, URL, app name);
// the dedup key and the parent are computed here so an illegal state cannot be
// expressed: an entity exists only through its constructor, and raw input that
// fails normalization comes back as an error naming the field, never dropped
// or guessed into shape.
//
// Ported from ARTEX-Pro db/nkey.go and db/assets.go (entity definitions,
// normalization, dedup keys and parent-child relations only; storage, company
// attribution and merge SQL are not part of this package).
// Original author: Autumn-27. Original license: AGPL-3.0.
// This repository is distributed with 4zrcin under AGPL-3.0.
package model

// Type enumerates the six entity kinds. The set is closed; the string values
// match the ARTEX-Pro assets.type column so the store layer can reuse them.
type Type string

const (
	TypeRootDomain Type = "root_domain"
	TypeSubdomain  Type = "subdomain"
	TypeIP         Type = "ip"
	TypeService    Type = "service"
	TypeApp        Type = "app"
	TypeEndpoint   Type = "endpoint"
)

// Entity is one asset entity in the hierarchy. All six concrete types are
// produced only by their constructors; because every field is unexported, an
// empty composite literal built outside this package stays inert (empty key,
// nil parent) and cannot carry a meaningful entity past validation.
type Entity interface {
	// Type is the entity kind.
	Type() Type
	// Key is the dedup key computed from the raw input at construction.
	// Two entities of the same type with equal keys denote the same asset.
	Key() string
	// Parent is the entity this one hangs under. Root domain and IP entities
	// have no parent and return nil.
	Parent() Entity
}
