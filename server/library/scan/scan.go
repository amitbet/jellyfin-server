// Port of the library scan pipeline: LibraryManager.ValidateMediaLibrary /
// ValidateMediaLibraryInternal, Folder.ValidateChildren (child diffing,
// removal of missing items), RefreshMediaLibraryTask ("Scan Media
// Library", key RefreshLibrary) and the post-scan steps
// (SeriesMetadataService.CreateSeasons, AlbumMetadataService
// UpdateMetadataFromChildren, the by-name validators).
//
// Jellyfin walks the tree recursively in one call; here the walk is an
// incremental, resumable job (jf.AddJob) driven by SQLite queues:
//
//	ScanFolders   folders still to list and resolve (one row per folder)
//	ScanRefresh   items to (re)probe and read local metadata for
//	ScanRemote    items to fetch remote (TMDb) metadata for (metadata pkg)
//	ScanLibraries one row per library being scanned (progress, phase)
//
// Each onJob call processes queue rows until ~2.5 s have passed; every row
// is handled in its own transaction together with the queue update, so an
// interrupted batch is redone safely.
//
// Exported API (stable; library controllers and the core use it):
//
//	RequestScan(libraryID string, full bool) error   "" = every library
//	RefreshItem(itemID string, opts RefreshOptions) error
//	Progress() []LibraryProgress; IsScanning() bool
//	TaskName, TaskKey ("Scan Media Library", "RefreshLibrary")
package scan

import (
	"errors"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/library"
	"github.com/amitbet/jellyfin-server/server/model"
	"github.com/amitbet/jellyfin-server/server/naming"
)

const (
	// TaskName and TaskKey identify the scheduled task (RefreshMediaLibraryTask).
	TaskName = "Scan Media Library"
	TaskKey  = "RefreshLibrary"
	// ScanInterval is the default trigger of the task (every 12 hours).
	ScanInterval = 12 * time.Hour
	// batchBudget bounds one onJob call.
	batchBudget = 2500 * time.Millisecond
)

// RefreshOptions mirrors MetadataRefreshOptions.
type RefreshOptions = library.RefreshOptions

func init() {
	jf.AddMigration("0300_scan_queues",
		`CREATE TABLE IF NOT EXISTS ScanLibraries (LibraryId TEXT PRIMARY KEY, Full INTEGER NOT NULL DEFAULT 0,
			Phase TEXT NOT NULL, Total INTEGER NOT NULL DEFAULT 0, Done INTEGER NOT NULL DEFAULT 0,
			Added INTEGER NOT NULL DEFAULT 0, Updated INTEGER NOT NULL DEFAULT 0, Removed INTEGER NOT NULL DEFAULT 0,
			StartedAt TEXT, FinishedAt TEXT)`,
		`CREATE TABLE IF NOT EXISTS ScanFolders (Seq INTEGER PRIMARY KEY AUTOINCREMENT, LibraryId TEXT NOT NULL,
			FolderId TEXT NOT NULL, Path TEXT NOT NULL, Full INTEGER NOT NULL DEFAULT 0)`,
		`CREATE INDEX IF NOT EXISTS IX_ScanFolders_Library ON ScanFolders (LibraryId)`,
		`CREATE TABLE IF NOT EXISTS ScanRefresh (ItemId TEXT PRIMARY KEY, LibraryId TEXT, Seq INTEGER NOT NULL,
			Mode TEXT NOT NULL DEFAULT 'Default', ReplaceMetadata INTEGER NOT NULL DEFAULT 0,
			ReplaceImages INTEGER NOT NULL DEFAULT 0, Attempts INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS ScanRemote (ItemId TEXT PRIMARY KEY, LibraryId TEXT, Seq INTEGER NOT NULL,
			ReplaceAll INTEGER NOT NULL DEFAULT 0, Attempts INTEGER NOT NULL DEFAULT 0, NotBefore INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS ScanMeta (Key TEXT PRIMARY KEY, Value TEXT)`,
	)
	jf.AddJob(&jf.Job{
		Name:                TaskName,
		Key:                 TaskKey,
		Description:         "Scans your media library for new files and refreshes metadata.",
		Category:            "Library",
		Run:                 runScanJob,
		DeferDuringPlayback: true,
		Trigger:             func() error { return RequestScan("", false) },
		Cancel:              CancelScan,
	})
	library.ScanLibraryHook = func(libraryID string, full bool) { _ = RequestScan(libraryID, full) }
	library.RefreshItemHook = func(itemID string, opts library.RefreshOptions) { _ = RefreshItem(itemID, opts) }
}

// nowFn is replaceable in tests.
var nowFn = func() time.Time { return time.Now().UTC() }

// ListDir lists a directory; tests may replace it.
var ListDir Lister = func(path string) ([]Entry, error) {
	infos, err := wasmserver.FS.List(path)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(infos))
	for _, i := range infos {
		p := i.Path
		if p == "" {
			p = naming.JoinPath(path, i.Name)
		}
		out = append(out, Entry{Path: p, IsDir: i.IsDir, Size: i.Size, MtimeMs: i.MtimeMs, CtimeMs: i.CtimeMs})
	}
	return out, nil
}

// LibraryProgress reports one library's scan.
type LibraryProgress struct {
	LibraryID string
	Phase     string // Walking, Refreshing, Finalizing, Completed
	Percent   float64
	Added     int
	Updated   int
	Removed   int
}

type libRow struct {
	LibraryId string
	Full      jf.Bool
	Phase     string
	Total     int64
	Done      int64
	Added     int64
	Updated   int64
	Removed   int64
}

// RequestScan queues a scan of a library (or of every library when
// libraryID is ""). full re-reads metadata of unchanged files too.
func RequestScan(libraryID string, full bool) error {
	vfs, err := library.VirtualFolders()
	if err != nil {
		return err
	}
	if err := library.EnsureRootFolders(); err != nil {
		return err
	}
	id := library.NormalizeID(libraryID)
	return library.InTx(func() error {
		for _, vf := range vfs {
			if id != "" && vf.ID != id && !strings.EqualFold(vf.Name, libraryID) {
				continue
			}
			if err := queueLibrary(vf, full); err != nil {
				return err
			}
		}
		// The dashboard refetches ScheduledTasks immediately. A short scan
		// can finish in one worker tick without ever reporting progress.
		if p, active := overallProgress(); active {
			jf.SetJobProgress(TaskName, p)
		}
		return nil
	})
}

func queueLibrary(vf library.VirtualFolder, full bool) error {
	var existing []libRow
	if err := jf.QueryRows(&existing, `SELECT LibraryId, Phase FROM ScanLibraries WHERE LibraryId = ?`, vf.ID); err != nil {
		return err
	}
	if len(existing) > 0 && existing[0].Phase != "Completed" {
		// already scanning; upgrade to a full scan if asked
		if full {
			_, err := jf.Exec(`UPDATE ScanLibraries SET Full = 1 WHERE LibraryId = ?`, vf.ID)
			return err
		}
		return nil
	}
	now := jf.DBTime(nowFn())
	if _, err := jf.Exec(`INSERT OR REPLACE INTO ScanLibraries (LibraryId, Full, Phase, Total, Done, Added, Updated, Removed, StartedAt)
		VALUES (?, ?, 'Walking', ?, 0, 0, 0, 0, ?)`, vf.ID, jf.B(full), len(vf.Locations), now); err != nil {
		return err
	}
	for _, loc := range vf.Locations {
		if _, err := jf.Exec(`INSERT INTO ScanFolders (LibraryId, FolderId, Path, Full) VALUES (?, ?, ?, ?)`,
			vf.ID, library.PhysicalFolderID(loc), loc, jf.B(full)); err != nil {
			return err
		}
	}
	setLibraryStatus(vf.ID, "Active", 0)
	return nil
}

func setLibraryStatus(id, status string, pct float64) {
	_, _ = jf.Exec(`UPDATE VirtualFolders SET RefreshStatus = ?, RefreshProgress = ? WHERE Id = ?`, status, pct, id)
}

// RefreshItem queues a metadata refresh of an item
// (ProviderManager.QueueRefresh). Recursive refreshes queue the children.
func RefreshItem(itemID string, opts RefreshOptions) error {
	id := library.NormalizeID(itemID)
	it, err := library.GetItem(id)
	if err != nil {
		return err
	}
	if it == nil {
		return errors.New("item not found")
	}
	mode := opts.MetadataRefreshMode
	if mode == "" {
		mode = "Default"
	}
	return library.InTx(func() error {
		if it.Kind == model.KindCollectionFolder || it.Kind == model.KindAggregateFolder || it.Kind == model.KindUserRootFolder {
			lib := ""
			if it.Kind == model.KindCollectionFolder {
				lib = it.ID
			}
			return RequestScan(lib, mode == "FullRefresh" || opts.ReplaceAllMetadata)
		}
		if err := queueRefresh(it.ID, "", mode, opts.ReplaceAllMetadata, opts.ReplaceAllImages); err != nil {
			return err
		}
		if opts.Recursive && it.IsFolder {
			if err := queueChildrenRefresh(it.ID, mode, opts, 0); err != nil {
				return err
			}
		}
		if opts.ReplaceAllMetadata || mode == "FullRefresh" {
			if err := queueRemote(it.ID, "", true); err != nil {
				return err
			}
		}
		return nil
	})
}

func queueChildrenRefresh(parentID, mode string, opts RefreshOptions, depth int) error {
	if depth > 6 {
		return nil
	}
	children, err := library.Children(parentID)
	if err != nil {
		return err
	}
	for _, c := range children {
		if err := queueRefresh(c.ID, "", mode, opts.ReplaceAllMetadata, opts.ReplaceAllImages); err != nil {
			return err
		}
		if opts.ReplaceAllMetadata || mode == "FullRefresh" {
			if err := queueRemote(c.ID, "", true); err != nil {
				return err
			}
		}
		if c.IsFolder {
			if err := queueChildrenRefresh(c.ID, mode, opts, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func nextSeq() int64 { return nowFn().UnixNano() }

func queueRefresh(itemID, libraryID, mode string, replaceMeta, replaceImages bool) error {
	_, err := jf.Exec(`INSERT INTO ScanRefresh (ItemId, LibraryId, Seq, Mode, ReplaceMetadata, ReplaceImages) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(ItemId) DO UPDATE SET Mode = excluded.Mode, ReplaceMetadata = MAX(ReplaceMetadata, excluded.ReplaceMetadata),
		ReplaceImages = MAX(ReplaceImages, excluded.ReplaceImages)`, itemID, libraryID, nextSeq(), mode, jf.B(replaceMeta), jf.B(replaceImages))
	return err
}

func queueRemote(itemID, libraryID string, replace bool) error {
	_, err := jf.Exec(`INSERT INTO ScanRemote (ItemId, LibraryId, Seq, ReplaceAll) VALUES (?, ?, ?, ?)
		ON CONFLICT(ItemId) DO UPDATE SET LibraryId = excluded.LibraryId, ReplaceAll = MAX(ReplaceAll, excluded.ReplaceAll)`, itemID, libraryID, nextSeq(), jf.B(replace))
	return err
}

// CancelScan stops running scans (DELETE /ScheduledTasks/Running/{id}).
func CancelScan() error {
	return library.InTx(func() error {
		for _, q := range []string{`DELETE FROM ScanFolders`, `DELETE FROM ScanRefresh`, `UPDATE ScanLibraries SET Phase = 'Completed', FinishedAt = ?`} {
			args := []any{}
			if strings.Contains(q, "?") {
				args = append(args, jf.DBTime(nowFn()))
			}
			if _, err := jf.Exec(q, args...); err != nil {
				return err
			}
		}
		_, err := jf.Exec(`UPDATE VirtualFolders SET RefreshStatus = 'Idle', RefreshProgress = NULL`)
		jf.FinishJob(TaskName, "Cancelled", "")
		return err
	})
}

// Progress returns the progress of libraries being scanned.
func Progress() []LibraryProgress {
	var rows []libRow
	_ = jf.QueryRows(&rows, `SELECT LibraryId, Full, Phase, Total, Done, Added, Updated, Removed FROM ScanLibraries`)
	out := []LibraryProgress{}
	for _, r := range rows {
		out = append(out, LibraryProgress{LibraryID: r.LibraryId, Phase: r.Phase, Percent: pct(r), Added: int(r.Added), Updated: int(r.Updated), Removed: int(r.Removed)})
	}
	return out
}

// IsScanning reports whether any library scan is running.
func IsScanning() bool {
	for _, p := range Progress() {
		if p.Phase != "Completed" {
			return true
		}
	}
	return false
}

func pct(r libRow) float64 {
	if r.Phase == "Completed" {
		return 100
	}
	if r.Total <= 0 {
		return 0
	}
	p := float64(r.Done) / float64(r.Total) * 100
	if p > 99 {
		p = 99
	}
	return p
}

func overallProgress() (float64, bool) {
	var rows []libRow
	_ = jf.QueryRows(&rows, `SELECT LibraryId, Phase, Total, Done FROM ScanLibraries WHERE Phase <> 'Completed'`)
	if len(rows) == 0 {
		return 100, false
	}
	sum := 0.0
	for _, r := range rows {
		p := pct(r)
		sum += p
		setLibraryStatus(r.LibraryId, "Active", p)
	}
	return sum / float64(len(rows)), true
}

func getMeta(key string) string {
	var rows []struct{ Value string }
	_ = jf.QueryRows(&rows, `SELECT Value FROM ScanMeta WHERE Key = ?`, key)
	if len(rows) == 0 {
		return ""
	}
	return rows[0].Value
}

func setMeta(key, value string) {
	_, _ = jf.Exec(`INSERT OR REPLACE INTO ScanMeta (Key, Value) VALUES (?, ?)`, key, value)
}

// runScanJob is one onJob step of the "Scan Media Library" task.
func runScanJob(nowMs int64) (int64, error) {
	if req, err := jf.TakeJobRequest(TaskName); err != nil {
		return 0, err
	} else if req {
		if err := RequestScan("", false); err != nil {
			return 0, err
		}
	}
	// Periodic trigger (default IntervalTrigger of 12 h).
	last, _ := time.Parse(time.RFC3339, getMeta("lastScheduledScan"))
	now := nowFn()
	if last.IsZero() {
		setMeta("lastScheduledScan", now.Format(time.RFC3339))
	} else if now.Sub(last) >= ScanInterval {
		setMeta("lastScheduledScan", now.Format(time.RFC3339))
		if err := RequestScan("", false); err != nil {
			return 0, err
		}
	}

	deadline := time.Now().Add(batchBudget)
	worked := false
	for time.Now().Before(deadline) {
		did, err := step()
		if err != nil {
			return 1000, err
		}
		if !did {
			break
		}
		worked = true
	}
	if p, active := overallProgress(); active {
		jf.SetJobProgress(TaskName, p)
		return 100, nil
	}
	if worked {
		return 100, nil
	}
	return 0, nil
}

// step does one unit of work: a folder, a refresh batch or a finalize
// step. It reports false when there is nothing to do.
func step() (bool, error) {
	var folders []struct {
		Seq       int64
		LibraryId string
		FolderId  string
		Path      string
		Full      jf.Bool
	}
	if err := jf.QueryRows(&folders, `SELECT Seq, LibraryId, FolderId, Path, Full FROM ScanFolders ORDER BY Seq LIMIT 1`); err != nil {
		return false, err
	}
	if len(folders) > 0 {
		f := folders[0]
		return true, walkFolder(f.Seq, f.LibraryId, f.FolderId, f.Path, bool(f.Full))
	}
	var refresh []refreshRow
	if err := jf.QueryRows(&refresh, `SELECT ItemId, LibraryId, Mode, ReplaceMetadata, ReplaceImages, Attempts FROM ScanRefresh ORDER BY Seq LIMIT 4`); err != nil {
		return false, err
	}
	if len(refresh) > 0 {
		for _, r := range refresh {
			if err := refreshQueued(r); err != nil {
				wasmserver.Log("warn", "scan: refresh", r.ItemId, err.Error())
				_, _ = jf.Exec(`UPDATE ScanRefresh SET Attempts = Attempts + 1, Seq = ? WHERE ItemId = ?`, nextSeq(), r.ItemId)
				_, _ = jf.Exec(`DELETE FROM ScanRefresh WHERE ItemId = ? AND Attempts >= 3`, r.ItemId)
			}
		}
		return true, nil
	}
	var libs []libRow
	if err := jf.QueryRows(&libs, `SELECT LibraryId, Full, Phase FROM ScanLibraries WHERE Phase <> 'Completed' ORDER BY LibraryId LIMIT 1`); err != nil {
		return false, err
	}
	if len(libs) > 0 {
		return true, finalizeLibrary(libs[0])
	}
	return false, nil
}

// ---- folder walk (Folder.ValidateChildren) ----

func loadParent(folderID string) (*Parent, *library.VirtualFolder, string, error) {
	it, err := library.GetItem(folderID)
	if err != nil || it == nil {
		return nil, nil, "", err
	}
	p := &Parent{Item: it}
	cur := it
	physical := it
	for i := 0; i < 64 && cur != nil; i++ {
		if cur.ParentID == "" || cur.ParentID == library.AggregateFolderID {
			physical = cur
			break
		}
		par, err := library.GetItem(cur.ParentID)
		if err != nil {
			return nil, nil, "", err
		}
		if par == nil {
			break
		}
		p.Ancestors = append(p.Ancestors, par.Kind)
		switch par.Kind {
		case model.KindSeries:
			if p.SeriesItem == nil {
				p.SeriesItem = par
			}
		case model.KindSeason:
			if p.SeasonItem == nil {
				p.SeasonItem = par
			}
		}
		cur = par
	}
	switch it.Kind {
	case model.KindSeries:
		p.SeriesItem = it
	case model.KindSeason:
		p.SeasonItem = it
	}
	p.IsTopParent = it.ParentID == library.AggregateFolderID
	vfs, err := library.VirtualFolders()
	if err != nil {
		return nil, nil, "", err
	}
	for i := range vfs {
		for _, loc := range vfs[i].Locations {
			if library.PhysicalFolderID(loc) == physical.ID {
				return p, &vfs[i], loc, nil
			}
		}
	}
	return p, nil, physical.Path, nil
}

func walkFolder(seq int64, libraryID, folderID, path string, full bool) error {
	parent, vf, root, err := loadParent(folderID)
	done := func() error {
		_, err := jf.Exec(`DELETE FROM ScanFolders WHERE Seq = ?`, seq)
		if err == nil {
			_, err = jf.Exec(`UPDATE ScanLibraries SET Done = Done + 1 WHERE LibraryId = ?`, libraryID)
		}
		return err
	}
	if err != nil {
		return err
	}
	if parent == nil {
		return done()
	}
	ct, opts := "", model.NewLibraryOptions()
	if vf != nil {
		ct, opts = vf.CollectionType, vf.LibraryOptions
	}
	r := NewResolver(ct, opts, ListDir)
	entries, lerr := r.List(path)
	if lerr != nil {
		var werr *wasmserver.Error
		if errors.As(lerr, &werr) && werr.Code == "PermissionDenied" {
			return done()
		}
		// A missing library path keeps its items (Jellyfin skips offline roots).
		wasmserver.Log("warn", "scan: list", path, lerr.Error())
		return done()
	}
	resolved := r.ResolveChildren(parent, entries, root)
	// Versions need their own file identity, probe, streams and user data.
	// Keep the parent for access checks and reconciliation on later scans.
	for _, primary := range resolved {
		for _, path := range primary.Data.LocalAlternateVersions {
			fi := r.lookup(path)
			if fi == nil {
				continue
			}
			alt := r.resolveVideo(&args{e: *fi, parent: parent}, primary.Kind, false)
			if alt == nil || !r.setInitialValues(alt, parent, fi) {
				continue
			}
			alt.PrimaryVersionID = primary.ID
			alt.IsInMixedFolder = primary.IsInMixedFolder
			resolved = append(resolved, alt)
		}
	}
	existing, err := library.Children(folderID)
	if err != nil {
		return err
	}
	byID := map[string]*library.Item{}
	for _, e := range existing {
		byID[e.ID] = e
	}
	var save, refresh []*library.Item
	var retryPosters []string
	var subfolders []*library.Item
	keep := map[string]bool{}
	added, updated := 0, 0
	for _, it := range resolved {
		if keep[it.ID] {
			continue
		}
		keep[it.ID] = true
		fillSeriesLinks(it, parent)
		old := byID[it.ID]
		switch {
		case old == nil:
			if it.PresentationUniqueKey == "" {
				it.PresentationUniqueKey = presentationKey(it, parent)
			}
			save = append(save, it)
			refresh = append(refresh, it)
			added++
		default:
			changed := fileChanged(old, it)
			if changed {
				mergeResolved(old, it)
				save = append(save, old)
				updated++
			}
			if changed || full || old.DateLastRefreshed == nil {
				refresh = append(refresh, old)
			} else if old.Kind == model.KindMovie && !old.IsLocked && opts.EnableInternetProviders {
				if img := old.GetImage("Primary", 0); img == nil || img.IsDynamicImage() {
					retryPosters = append(retryPosters, old.ID)
				}
			}
			it = old
		}
		if walkable(it) {
			subfolders = append(subfolders, it)
		}
	}
	var removed []string
	for _, e := range existing {
		if !keep[e.ID] && !isVirtualKeep(e) {
			removed = append(removed, e.ID)
		}
	}
	err = library.InTx(func() error {
		if len(save) > 0 {
			if err := library.SaveItems(save); err != nil {
				return err
			}
		}
		if len(removed) > 0 {
			if err := library.DeleteItem(removed...); err != nil {
				return err
			}
		}
		// A NULL LibraryId marks a poster-only retry. Regular refreshes
		// always supply a string (including "" for individual requests).
		for _, id := range retryPosters {
			if _, err := jf.Exec(`INSERT OR IGNORE INTO ScanRemote (ItemId, Seq) VALUES (?, ?)`, id, nextSeq()); err != nil {
				return err
			}
		}
		for _, it := range refresh {
			mode := "Default"
			if full {
				mode = "FullRefresh"
			}
			if err := queueRefresh(it.ID, libraryID, mode, false, false); err != nil {
				return err
			}
		}
		for _, f := range subfolders {
			if _, err := jf.Exec(`INSERT INTO ScanFolders (LibraryId, FolderId, Path, Full) VALUES (?, ?, ?, ?)`, libraryID, f.ID, f.Path, jf.B(full)); err != nil {
				return err
			}
		}
		if _, err := jf.Exec(`UPDATE ScanLibraries SET Total = Total + ?, Added = Added + ?, Updated = Updated + ?, Removed = Removed + ? WHERE LibraryId = ?`,
			len(subfolders)+len(refresh), added, updated, len(removed), libraryID); err != nil {
			return err
		}
		return done()
	})
	if err != nil {
		return err
	}
	queueKeyframes(resolved)
	if added+updated+len(removed) > 0 {
		var a, u []string
		for _, it := range save {
			if byID[it.ID] == nil {
				a = append(a, it.ID)
			} else {
				u = append(u, it.ID)
			}
		}
		library.NotifyLibraryChanged(a, u, removed)
	}
	return nil
}

// isVirtualKeep keeps items that have no file of their own (virtual
// seasons created by CreateSeasons, server-created items).
func isVirtualKeep(it *library.Item) bool {
	if it.Kind == model.KindSeason && (it.Path == "" || it.Data.Extra["VirtualSeason"] == "true") {
		return true
	}
	return library.IsVirtualDataPath(it.Path)
}

// walkable reports whether a resolved item is a folder whose children are
// resolved (Folder.ValidateChildren recursion).
func walkable(it *library.Item) bool {
	if !it.IsFolder {
		return false
	}
	switch it.Kind {
	case model.KindPlaylist:
		return false
	}
	return it.Path != "" && !library.IsVirtualDataPath(it.Path)
}

// fileChanged is BaseItem.RequiresRefresh / the date-modified check of
// Folder.ValidateChildren.
func fileChanged(old, cur *library.Item) bool {
	if cur.DateModified != nil && (old.DateModified == nil || !old.DateModified.Equal(*cur.DateModified)) {
		if cur.IsFolder {
			return false // folder mtimes change with children; not a content change
		}
		return true
	}
	if strings.Join(old.Data.AdditionalParts, "|") != strings.Join(cur.Data.AdditionalParts, "|") ||
		strings.Join(old.Data.LocalAlternateVersions, "|") != strings.Join(cur.Data.LocalAlternateVersions, "|") {
		return true
	}
	return old.IsInMixedFolder != cur.IsInMixedFolder || old.PrimaryVersionID != cur.PrimaryVersionID
}

// mergeResolved copies the path-derived values of a re-resolved item onto
// the stored one (keeping its metadata).
func mergeResolved(old, cur *library.Item) {
	old.PrimaryVersionID = cur.PrimaryVersionID
	old.Size = cur.Size
	old.DateModified = cur.DateModified
	old.IsInMixedFolder = cur.IsInMixedFolder
	old.Data.AdditionalParts = cur.Data.AdditionalParts
	old.Data.LocalAlternateVersions = cur.Data.LocalAlternateVersions
	old.Data.VideoType = cur.Data.VideoType
	old.Data.IsoType = cur.Data.IsoType
	old.Data.IsPlaceHolder = cur.Data.IsPlaceHolder
	if old.Data.Video3DFormat == "" {
		old.Data.Video3DFormat = cur.Data.Video3DFormat
	}
	old.People = nil
}

// fillSeriesLinks sets the IHasSeries/Season values BaseItemRepository
// persists (FindSeriesId, FindSeriesName, FindSeasonId, FindSeasonName,
// FindSeriesPresentationUniqueKey).
func fillSeriesLinks(it *library.Item, p *Parent) {
	switch it.Kind {
	case model.KindSeason:
		if s := p.SeriesItem; s != nil {
			it.SeriesID, it.SeriesName = s.ID, s.Name
			it.SeriesPresentationUniqueKey = s.GetPresentationUniqueKey()
		}
	case model.KindEpisode:
		if s := p.SeriesItem; s != nil {
			it.SeriesID, it.SeriesName = s.ID, s.Name
			it.SeriesPresentationUniqueKey = s.GetPresentationUniqueKey()
		}
		if s := p.SeasonItem; s != nil {
			it.SeasonID, it.SeasonName = s.ID, s.Name
		}
	}
}

// presentationKey is CreatePresentationUniqueKey for new items.
func presentationKey(it *library.Item, p *Parent) string {
	switch it.Kind {
	case model.KindSeason:
		if it.IndexNumber != nil && p.SeriesItem != nil {
			return p.SeriesItem.GetPresentationUniqueKey() + "-" + pad3(*it.IndexNumber)
		}
	case model.KindMusicArtist:
		return "Artist-" + library.RemoveDiacritics(it.Name)
	}
	return it.ID
}

func pad3(n int) string {
	s := ""
	if n < 0 {
		s, n = "-", -n
	}
	d := []byte{byte('0' + n/100%10), byte('0' + n/10%10), byte('0' + n%10)}
	if n >= 1000 {
		return s + itoa(n)
	}
	return s + string(d)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
