// Cross-package hooks. The library package must not import scan or media,
// so those packages set these function variables from their init().
package library

import (
	"encoding/json"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// RefreshOptions mirrors MetadataRefreshOptions as ItemRefreshController
// builds it.
type RefreshOptions struct {
	MetadataRefreshMode string // None, ValidationOnly, Default, FullRefresh
	ImageRefreshMode    string
	ReplaceAllMetadata  bool
	ReplaceAllImages    bool
	RegenerateTrickplay bool
	Recursive           bool
}

// RefreshItemHook queues a metadata refresh of an item
// (ProviderManager.QueueRefresh). The scan package sets it.
var RefreshItemHook = func(itemID string, opts RefreshOptions) {}

// ScanLibraryHook queues a library scan (LibraryManager.ValidateMediaLibrary).
// libraryID "" scans every library; full forces a rescan of unchanged
// files. The scan package sets it.
var ScanLibraryHook = func(libraryID string, full bool) {}

// RemoteSearchHook answers ItemLookupController remote searches
// (/Items/RemoteSearch/{Type}); the scan package may set it. kind is the
// route's type (Movie, Series, ...); body is the RemoteSearchQuery JSON.
// The default returns no results.
var RemoteSearchHook = func(kind string, body json.RawMessage) ([]any, error) { return []any{}, nil }

// ApplyRemoteSearchHook applies a chosen RemoteSearchResult to an item
// (/Items/RemoteSearch/Apply/{itemId}).
var ApplyRemoteSearchHook = func(itemID string, body json.RawMessage, replaceAllImages bool) error { return nil }

// MediaSourcesFor returns the item's static media sources
// (MediaSourceManager.GetStaticMediaSources). The media package sets it;
// the result is placed in BaseItemDto.MediaSources ([]model.MediaSourceInfo).
// nil means "not available" and leaves the field unset. batch (may be nil)
// holds rows already read for the page the item is on.
var MediaSourcesFor = func(it *Item, userID string, batch *MediaBatch) any { return nil }

// Publish sends a server event to WebSocket clients (UserDataChanged,
// LibraryChanged). The core package wires it to its session messaging.
// messageType is the SessionMessageType name; data is the payload.
var Publish = func(messageType string, data any, userID string) {}

// UserDataChangeInfo is MediaBrowser.Model.Session.UserDataChangeInfo.
type UserDataChangeInfo struct {
	UserId       string                  `json:"UserId"`
	UserDataList []model.UserItemDataDto `json:"UserDataList"`
}

// LibraryUpdateInfo is MediaBrowser.Model.Entities.LibraryUpdateInfo.
type LibraryUpdateInfo struct {
	FoldersAddedTo     []string `json:"FoldersAddedTo"`
	FoldersRemovedFrom []string `json:"FoldersRemovedFrom"`
	ItemsAdded         []string `json:"ItemsAdded"`
	ItemsRemoved       []string `json:"ItemsRemoved"`
	ItemsUpdated       []string `json:"ItemsUpdated"`
	CollectionFolders  []string `json:"CollectionFolders"`
	IsEmpty            bool     `json:"IsEmpty"`
}

// NotifyLibraryChanged publishes a LibraryChanged message
// (LibraryChangedNotifier). The scanner calls it after a batch.
func NotifyLibraryChanged(added, updated, removed []string) {
	info := LibraryUpdateInfo{FoldersAddedTo: []string{}, FoldersRemovedFrom: []string{}, ItemsAdded: nz(added), ItemsUpdated: nz(updated), ItemsRemoved: nz(removed), CollectionFolders: []string{}}
	info.IsEmpty = len(added)+len(updated)+len(removed) == 0
	Publish("LibraryChanged", info, "")
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// TrickplayFor returns preview dimensions by visible media source and width.
var TrickplayFor = func(*Item, *jf.User) map[string]map[string]any { return map[string]map[string]any{} }
