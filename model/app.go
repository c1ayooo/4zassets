package model

import "fmt"

// App is an application entity (a mobile app or similar, not a web page).
// The dedup key is the bundle ID when present, otherwise the app name — the
// two partial unique indexes of the reference. The parent is the service the
// app was discovered through; the reference keeps app assets standalone, the
// parent link here is part of this package's contract so the hierarchy stays
// walkable.
type App struct {
	name     string
	bundleID string
	parent   *Service
}

// NewApp builds an app entity. Exactly one dedup identity applies: with a
// bundle ID the name is descriptive only; without one the name is the key.
// The parent service is required — an app always arrives through a service.
func NewApp(name, bundleID string, service *Service) (*App, error) {
	if name == "" {
		return nil, fmt.Errorf("name 为空：应用需要一个非空名称")
	}
	if service == nil {
		return nil, fmt.Errorf("service 为 nil：应用必须挂在某一个服务下")
	}
	return &App{name: name, bundleID: bundleID, parent: service}, nil
}

func (a *App) Type() Type     { return TypeApp }
func (a *App) Parent() Entity { return a.parent }

// Key returns "bundle:<bundle_id>" when a bundle ID is present, otherwise
// "name:<app_name>". The prefix keeps the two identities apart: an app
// keyed by bundle and a nameless-bundle app with the same string are
// different assets, as in the reference indexes.
func (a *App) Key() string {
	if a.bundleID != "" {
		return "bundle:" + a.bundleID
	}
	return "name:" + a.name
}

func (a *App) Name() string     { return a.name }
func (a *App) BundleID() string { return a.bundleID }
