// Port of the library folder structure: Emby.Server.Implementations/Library/
// LibraryManager.cs (RootFolder, GetUserRootFolder, GetVirtualFolders,
// AddVirtualFolder, RemoveVirtualFolder, AddMediaPath, UpdateMediaPath,
// RemoveMediaPath), MediaBrowser.Controller/Entities/CollectionFolder.cs
// (LibraryOptions, PhysicalLocations, PhysicalFolderIds) and
// AggregateFolder/UserRootFolder. Jellyfin keeps virtual folders on disk
// (root/default/<Name>/*.mblink + options.xml); here they are rows of the
// VirtualFolders table.
package library

import (
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// Fixed folder ids: GetNewItemId of the program-data relative paths
// "root" (AggregateFolder) and "root\default" (UserRootFolder).
var (
	AggregateFolderID = NewItemID(`root`, model.KindAggregateFolder)
	UserRootFolderID  = NewItemID(`root\default`, model.KindUserRootFolder)
)

// Program-data folders that hold server-created items (Jellyfin's
// <data>/playlists and <data>/collections). They are virtual: the scanner
// must not list them on disk.
const (
	PlaylistsPath   = "/jellyfin-data/playlists"
	CollectionsPath = "/jellyfin-data/collections"
)

// PlaylistsFolderID is the PlaylistsFolder (ManualPlaylistsFolder) item.
var PlaylistsFolderID = NewItemID(PlaylistsPath, model.KindPlaylistsFolder)

// IsVirtualDataPath reports paths of server-created items (playlists,
// collections) that have no files.
func IsVirtualDataPath(p string) bool { return strings.HasPrefix(p, "/jellyfin-data/") }

// CollectionFolderPath is the virtual path of a library's CollectionFolder.
func CollectionFolderPath(name string) string { return `root\default\` + name }

// CollectionFolderID is the CollectionFolder item id of a library.
func CollectionFolderID(name string) string {
	return NewItemID(CollectionFolderPath(name), model.KindCollectionFolder)
}

// PhysicalFolderID is the id of the Folder item for a library path. Scanners
// use it as ParentId of top-level content.
func PhysicalFolderID(p string) string { return NewItemID(cleanPath(p), model.KindFolder) }

func cleanPath(p string) string {
	if p == "" {
		return p
	}
	c := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if strings.Contains(p, "\\") && !strings.HasPrefix(p, "/") {
		return strings.ReplaceAll(c, "/", "\\")
	}
	return c
}

// VirtualFolder is one library (VirtualFolderInfo plus its id).
type VirtualFolder struct {
	ID              string
	Name            string
	CollectionType  string // "" = mixed
	Locations       []string
	LibraryOptions  *model.LibraryOptions
	RefreshStatus   string
	RefreshProgress *float64
}

type vfRow struct {
	Id              string
	Name            string
	CollectionType  *string
	Locations       string
	LibraryOptions  string
	RefreshStatus   *string
	RefreshProgress *float64
}

func (r vfRow) toVF() VirtualFolder {
	vf := VirtualFolder{ID: r.Id, Name: r.Name, CollectionType: str(r.CollectionType), RefreshStatus: str(r.RefreshStatus), RefreshProgress: r.RefreshProgress}
	_ = json.Unmarshal([]byte(r.Locations), &vf.Locations)
	if vf.Locations == nil {
		vf.Locations = []string{}
	}
	vf.LibraryOptions = model.NewLibraryOptions()
	_ = json.Unmarshal([]byte(r.LibraryOptions), vf.LibraryOptions)
	if vf.LibraryOptions.PathInfos == nil {
		vf.LibraryOptions.PathInfos = []model.MediaPathInfo{}
	}
	return vf
}

// VirtualFolders is LibraryManager.GetVirtualFolders (sorted by name).
func VirtualFolders() ([]VirtualFolder, error) {
	var rows []vfRow
	if err := jf.QueryRows(&rows, `SELECT Id, Name, CollectionType, Locations, LibraryOptions, RefreshStatus, RefreshProgress FROM VirtualFolders ORDER BY Name COLLATE NOCASE`); err != nil {
		return nil, err
	}
	out := make([]VirtualFolder, len(rows))
	for i, r := range rows {
		out[i] = r.toVF()
	}
	return out, nil
}

// GetVirtualFolder returns the library by name or CollectionFolder id.
func GetVirtualFolder(nameOrID string) (*VirtualFolder, error) {
	var rows []vfRow
	if err := jf.QueryRows(&rows, `SELECT Id, Name, CollectionType, Locations, LibraryOptions, RefreshStatus, RefreshProgress FROM VirtualFolders WHERE Name = ? COLLATE NOCASE OR Id = ?`, nameOrID, NormalizeID(nameOrID)); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	vf := rows[0].toVF()
	return &vf, nil
}

// LibraryOptionsFor returns the LibraryOptions of the library containing
// an item (CollectionFolder.GetLibraryOptions / LibraryManager.GetLibraryOptions).
func LibraryOptionsFor(it *Item) (*model.LibraryOptions, error) {
	vfs, err := VirtualFolders()
	if err != nil {
		return nil, err
	}
	for _, vf := range vfs {
		if vf.ID == it.ID || slices.Contains(physicalIDs(vf), it.TopParentID) {
			return vf.LibraryOptions, nil
		}
	}
	return model.NewLibraryOptions(), nil
}

func physicalIDs(vf VirtualFolder) []string {
	ids := make([]string, len(vf.Locations))
	for i, l := range vf.Locations {
		ids[i] = PhysicalFolderID(l)
	}
	return ids
}

func saveVF(vf *VirtualFolder) error {
	locs, _ := json.Marshal(vf.Locations)
	if vf.LibraryOptions == nil {
		vf.LibraryOptions = model.NewLibraryOptions()
	}
	vf.LibraryOptions.PathInfos = make([]model.MediaPathInfo, len(vf.Locations))
	for i, l := range vf.Locations {
		vf.LibraryOptions.PathInfos[i] = model.MediaPathInfo{Path: l}
	}
	opts, _ := json.Marshal(vf.LibraryOptions)
	_, err := jf.Exec(`INSERT INTO VirtualFolders (Id, Name, CollectionType, Locations, LibraryOptions, DateCreated) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(Id) DO UPDATE SET Name = excluded.Name, CollectionType = excluded.CollectionType, Locations = excluded.Locations, LibraryOptions = excluded.LibraryOptions`,
		vf.ID, vf.Name, nullStr(vf.CollectionType), string(locs), string(opts), nowUTC().Format(dbTimeLayout))
	return err
}

// ErrLibraryExists is returned when a library name is taken.
var ErrLibraryExists = errors.New("a media library with the same name already exists")

// AddVirtualFolder is LibraryManager.AddVirtualFolder.
func AddVirtualFolder(name, collectionType string, opts *model.LibraryOptions, refresh bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("name is required")
	}
	if existing, err := GetVirtualFolder(name); err != nil {
		return err
	} else if existing != nil {
		return ErrLibraryExists
	}
	if opts == nil {
		opts = model.NewLibraryOptions()
	}
	vf := &VirtualFolder{ID: CollectionFolderID(name), Name: name, CollectionType: collectionType, LibraryOptions: opts}
	for _, p := range opts.PathInfos {
		if p.Path != "" && !slices.Contains(vf.Locations, p.Path) {
			vf.Locations = append(vf.Locations, p.Path)
		}
	}
	if vf.Locations == nil {
		vf.Locations = []string{}
	}
	if err := InTx(func() error {
		if err := saveVF(vf); err != nil {
			return err
		}
		return EnsureRootFolders()
	}); err != nil {
		return err
	}
	if refresh {
		ScanLibraryHook(vf.ID, false)
	}
	return nil
}

// RemoveVirtualFolder is LibraryManager.RemoveVirtualFolder.
func RemoveVirtualFolder(name string, refresh bool) error {
	vf, err := GetVirtualFolder(name)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("The media collection does not exist")
	}
	if err := InTx(func() error {
		if _, err := jf.Exec(`DELETE FROM VirtualFolders WHERE Id = ?`, vf.ID); err != nil {
			return err
		}
		return EnsureRootFolders()
	}); err != nil {
		return err
	}
	if refresh {
		ScanLibraryHook("", false)
	}
	return nil
}

// RenameVirtualFolder is LibraryStructureController.RenameVirtualFolder.
func RenameVirtualFolder(name, newName string, refresh bool) error {
	vf, err := GetVirtualFolder(name)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("The media collection does not exist")
	}
	if strings.EqualFold(name, newName) && name == newName {
		return nil
	}
	if !strings.EqualFold(name, newName) {
		if other, err := GetVirtualFolder(newName); err != nil {
			return err
		} else if other != nil {
			return ErrLibraryExists
		}
	}
	if err := InTx(func() error {
		if _, err := jf.Exec(`DELETE FROM VirtualFolders WHERE Id = ?`, vf.ID); err != nil {
			return err
		}
		oldID := vf.ID
		vf.Name, vf.ID = newName, CollectionFolderID(newName)
		if err := saveVF(vf); err != nil {
			return err
		}
		if oldID != vf.ID {
			// The virtual folder ID is derived from its name. Move both preferences
			// and access restrictions in the same transaction as the rename.
			users, err := jf.Users()
			if err != nil {
				return err
			}
			for _, u := range users {
				changed := false
				for _, ids := range [][]string{u.Policy.EnabledFolders, u.Policy.BlockedMediaFolders, u.Configuration.GroupedFolders, u.Configuration.OrderedViews, u.Configuration.LatestItemsExcludes, u.Configuration.MyMediaExcludes} {
					for i, id := range ids {
						if NormalizeID(id) == oldID {
							ids[i] = vf.ID
							changed = true
						}
					}
				}
				if changed {
					if err := jf.SaveUser(u); err != nil {
						return err
					}
				}
			}
			if err := DeleteItem(oldID); err != nil {
				return err
			}
		}
		return EnsureRootFolders()
	}); err != nil {
		return err
	}
	if refresh {
		ScanLibraryHook(vf.ID, false)
	}
	return nil
}

// AddMediaPath is LibraryManager.AddMediaPath.
func AddMediaPath(name string, info model.MediaPathInfo, refresh bool) error {
	vf, err := GetVirtualFolder(name)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("The media collection does not exist")
	}
	if info.Path == "" {
		return jf.BadRequest("path is required")
	}
	if !slices.Contains(vf.Locations, info.Path) {
		vf.Locations = append(vf.Locations, info.Path)
	}
	if err := InTx(func() error {
		if err := saveVF(vf); err != nil {
			return err
		}
		return EnsureRootFolders()
	}); err != nil {
		return err
	}
	if refresh {
		ScanLibraryHook(vf.ID, false)
	}
	return nil
}

// UpdateMediaPath is LibraryManager.UpdateMediaPath (path infos carry no
// extra data besides Path since 10.9).
func UpdateMediaPath(name string, info model.MediaPathInfo) error {
	vf, err := GetVirtualFolder(name)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("The media collection does not exist")
	}
	return saveVF(vf)
}

// RemoveMediaPath is LibraryManager.RemoveMediaPath.
func RemoveMediaPath(name, p string, refresh bool) error {
	vf, err := GetVirtualFolder(name)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("The media collection does not exist")
	}
	i := slices.Index(vf.Locations, p)
	if i < 0 {
		return jf.NotFound("The media folder does not exist")
	}
	vf.Locations = slices.Delete(vf.Locations, i, i+1)
	if err := InTx(func() error {
		if err := saveVF(vf); err != nil {
			return err
		}
		return EnsureRootFolders()
	}); err != nil {
		return err
	}
	if refresh {
		ScanLibraryHook(vf.ID, false)
	}
	return nil
}

// UpdateLibraryOptions is LibraryStructureController.UpdateLibraryOptions.
func UpdateLibraryOptions(id string, opts *model.LibraryOptions) error {
	vf, err := GetVirtualFolder(id)
	if err != nil {
		return err
	}
	if vf == nil {
		return jf.NotFound("library not found")
	}
	if opts == nil {
		opts = model.NewLibraryOptions()
	}
	vf.LibraryOptions = opts
	return saveVF(vf)
}

// Live channels are kept out of ordinary BaseItems queries. Their ID prefix
// avoids an extra channel query for every library lookup.
func virtualItem(id string) *Item {
	if strings.HasPrefix(id, "f12c") {
		var ch tvChannel
		if ok, err := jf.QueryOne(&ch, currentChannels+" WHERE c.Id=?", id); ok && err == nil {
			return ch.item()
		}
	}
	return nil
}

// EnsureRootFolders creates and updates the folder tree for the configured
// libraries: the AggregateFolder, the UserRootFolder, one CollectionFolder
// per library and one physical Folder per library path. Folders of removed
// libraries/paths are deleted with their content.
func EnsureRootFolders() error {
	vfs, err := VirtualFolders()
	if err != nil {
		return err
	}
	return InTx(func() error {
		existing, err := loadItems(`WHERE Id IN (?, ?)`, AggregateFolderID, UserRootFolderID)
		if err != nil {
			return err
		}
		has := map[string]*Item{}
		for _, it := range existing {
			has[it.ID] = it
		}
		var save []*Item
		if has[AggregateFolderID] == nil {
			save = append(save, &Item{ID: AggregateFolderID, Kind: model.KindAggregateFolder, Name: "root", Path: "root", IsFolder: true})
		}
		if has[UserRootFolderID] == nil {
			save = append(save, &Item{ID: UserRootFolderID, Kind: model.KindUserRootFolder, Name: "Media Folders", Path: `root\default`, IsFolder: true})
		}
		if pl, err := GetItem(PlaylistsFolderID); err != nil {
			return err
		} else if pl == nil {
			save = append(save, &Item{ID: PlaylistsFolderID, Kind: model.KindPlaylistsFolder, Name: "Playlists", Path: PlaylistsPath, ParentID: AggregateFolderID, IsFolder: true})
		}
		wantCF := map[string]bool{}
		wantPF := map[string]bool{}
		for _, vf := range vfs {
			cf, err := GetItem(vf.ID)
			if err != nil {
				return err
			}
			if cf == nil {
				cf = &Item{ID: vf.ID, Kind: model.KindCollectionFolder, IsFolder: true}
			}
			cf.Name, cf.Path, cf.ParentID = vf.Name, CollectionFolderPath(vf.Name), UserRootFolderID
			cf.Data.CollectionType = vf.CollectionType
			cf.Data.PhysicalLocations = append([]string(nil), vf.Locations...)
			cf.Data.PhysicalFolderIds = physicalIDs(vf)
			save = append(save, cf)
			wantCF[vf.ID] = true
			for _, loc := range vf.Locations {
				id := PhysicalFolderID(loc)
				if wantPF[id] {
					continue
				}
				wantPF[id] = true
				pf, err := GetItem(id)
				if err != nil {
					return err
				}
				if pf == nil {
					name := path.Base(strings.ReplaceAll(loc, "\\", "/"))
					save = append(save, &Item{ID: id, Kind: model.KindFolder, Name: name, Path: loc, ParentID: AggregateFolderID, IsFolder: true})
				}
			}
		}
		if err := SaveItems(save); err != nil {
			return err
		}
		// remove stale collection folders and physical folders
		var stale []struct{ Id string }
		if err := jf.QueryRows(&stale, `SELECT Id FROM BaseItems WHERE (Type = ? AND ParentId = ?) OR (Type = ? AND ParentId = ?)`,
			TypeName(model.KindCollectionFolder), UserRootFolderID, TypeName(model.KindFolder), AggregateFolderID); err != nil {
			return err
		}
		var del []string
		for _, s := range stale {
			if !wantCF[s.Id] && !wantPF[s.Id] {
				del = append(del, s.Id)
			}
		}
		if len(del) > 0 {
			return DeleteItem(del...)
		}
		return nil
	})
}

func init() {
	jf.OnStartup(EnsureRootFolders)
	jf.OnStartupWizardChanged(func() { ScanLibraryHook("", false) })
}
