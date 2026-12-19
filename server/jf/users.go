// Users: port of Jellyfin.Server.Implementations/Users/UserManager.cs,
// MediaBrowser.Model/Users/UserPolicy.cs, MediaBrowser.Model/Configuration/
// UserConfiguration.cs, MediaBrowser.Model/Dto/UserDto.cs and
// Jellyfin.Data/UserEntityExtensions.cs.
//
// Storage: table Users keeps the EF User scalar columns; the EF
// Permissions/Preferences/AccessSchedules child tables are folded into
// the Policy and Configuration JSON columns (only core reads them).
//
// Cross-package API (stable):
//
//	jf.User                                  user with .Policy (UserPolicy) and .Configuration (UserConfiguration)
//	jf.CurrentUser(c) (*User, error)         the caller's user; nil (no error) for API keys / anonymous
//	jf.RequireUser(c) (*User, error)         like CurrentUser but 401 when there is none
//	jf.UserFor(c, userID string) (*User, error)  RequestHelpers.GetUserId + load: "" = caller; another user needs admin; 404 when missing
//	jf.GetUser(id) (*User, error)            nil when missing
//	jf.GetUserByName(name) (*User, error)
//	jf.Users() ([]*User, error)
//	jf.UserDtoOf(u, remoteEndPoint) UserDto  UserManager.GetUserDto
//	(u *User) HasPermission(kind) / IsAdmin() / IsDisabled() / IsParentalScheduleAllowed()
//	jf.SetUserProfileImage(userID, path string, modified time.Time) error; jf.ClearUserProfileImage(userID)
//	jf.ImageCacheTag(path string, modified time.Time) string   ImageProcessor.GetImageCacheTag
//	jf.OnUserDeleted(fn func(userID string))   cleanup hooks for other packages
package jf

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AccessSchedule ports Entities/AccessSchedule.cs.
type AccessSchedule struct {
	ID        int     `json:"Id"`
	UserID    string  `json:"UserId"`
	DayOfWeek string  `json:"DayOfWeek"` // Sunday..Saturday, Everyday, Weekday, Weekend
	StartHour float64 `json:"StartHour"`
	EndHour   float64 `json:"EndHour"`
}

// UserPolicy ports MediaBrowser.Model/Users/UserPolicy.cs.
type UserPolicy struct {
	IsAdministrator                  bool             `json:"IsAdministrator"`
	IsHidden                         bool             `json:"IsHidden"`
	EnableCollectionManagement       bool             `json:"EnableCollectionManagement"`
	EnableSubtitleManagement         bool             `json:"EnableSubtitleManagement"`
	EnableLyricManagement            bool             `json:"EnableLyricManagement"`
	IsDisabled                       bool             `json:"IsDisabled"`
	MaxParentalRating                *int             `json:"MaxParentalRating,omitempty"`
	MaxParentalSubRating             *int             `json:"MaxParentalSubRating,omitempty"`
	BlockedTags                      []string         `json:"BlockedTags"`
	AllowedTags                      []string         `json:"AllowedTags"`
	EnableUserPreferenceAccess       bool             `json:"EnableUserPreferenceAccess"`
	AccessSchedules                  []AccessSchedule `json:"AccessSchedules"`
	BlockUnratedItems                []string         `json:"BlockUnratedItems"`
	EnableRemoteControlOfOtherUsers  bool             `json:"EnableRemoteControlOfOtherUsers"`
	EnableSharedDeviceControl        bool             `json:"EnableSharedDeviceControl"`
	EnableRemoteAccess               bool             `json:"EnableRemoteAccess"`
	EnableLiveTvManagement           bool             `json:"EnableLiveTvManagement"`
	EnableLiveTvAccess               bool             `json:"EnableLiveTvAccess"`
	EnableMediaPlayback              bool             `json:"EnableMediaPlayback"`
	EnableAudioPlaybackTranscoding   bool             `json:"EnableAudioPlaybackTranscoding"`
	EnableVideoPlaybackTranscoding   bool             `json:"EnableVideoPlaybackTranscoding"`
	EnablePlaybackRemuxing           bool             `json:"EnablePlaybackRemuxing"`
	ForceRemoteSourceTranscoding     bool             `json:"ForceRemoteSourceTranscoding"`
	EnableContentDeletion            bool             `json:"EnableContentDeletion"`
	EnableContentDeletionFromFolders []string         `json:"EnableContentDeletionFromFolders"`
	EnableContentDownloading         bool             `json:"EnableContentDownloading"`
	EnableSyncTranscoding            bool             `json:"EnableSyncTranscoding"`
	EnableMediaConversion            bool             `json:"EnableMediaConversion"`
	EnabledDevices                   []string         `json:"EnabledDevices"`
	EnableAllDevices                 bool             `json:"EnableAllDevices"`
	EnabledChannels                  []string         `json:"EnabledChannels"`
	EnableAllChannels                bool             `json:"EnableAllChannels"`
	EnabledFolders                   []string         `json:"EnabledFolders"`
	EnableAllFolders                 bool             `json:"EnableAllFolders"`
	InvalidLoginAttemptCount         int              `json:"InvalidLoginAttemptCount"`
	LoginAttemptsBeforeLockout       int              `json:"LoginAttemptsBeforeLockout"`
	MaxActiveSessions                int              `json:"MaxActiveSessions"`
	EnablePublicSharing              bool             `json:"EnablePublicSharing"`
	BlockedMediaFolders              []string         `json:"BlockedMediaFolders"`
	BlockedChannels                  []string         `json:"BlockedChannels"`
	RemoteClientBitrateLimit         int              `json:"RemoteClientBitrateLimit"`
	AuthenticationProviderID         string           `json:"AuthenticationProviderId"`
	PasswordResetProviderID          string           `json:"PasswordResetProviderId"`
	SyncPlayAccess                   string           `json:"SyncPlayAccess"`
}

// Provider ids Jellyfin stores (type full names).
const (
	DefaultAuthProviderID          = "Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider"
	DefaultPasswordResetProviderID = "Jellyfin.Server.Implementations.Users.DefaultPasswordResetProvider"
)

// DefaultUserPolicy returns the policy of a user created by
// CreateUserInternalAsync (User.AddDefaultPermissions + AddDefaultPreferences).
func DefaultUserPolicy() UserPolicy {
	return UserPolicy{
		IsHidden: true, EnableUserPreferenceAccess: true, EnableSharedDeviceControl: true, EnableRemoteAccess: true,
		EnableLiveTvAccess: true, EnableMediaPlayback: true, EnableAudioPlaybackTranscoding: true,
		EnableVideoPlaybackTranscoding: true, EnablePlaybackRemuxing: true, EnableContentDownloading: true,
		EnableSyncTranscoding: true, EnableMediaConversion: true, EnableAllDevices: true, EnableAllChannels: true,
		EnableAllFolders: true, EnablePublicSharing: true, LoginAttemptsBeforeLockout: -1,
		BlockedTags: []string{}, AllowedTags: []string{}, AccessSchedules: []AccessSchedule{}, BlockUnratedItems: []string{},
		EnableContentDeletionFromFolders: []string{}, EnabledDevices: []string{}, EnabledChannels: []string{},
		EnabledFolders: []string{}, BlockedMediaFolders: []string{}, BlockedChannels: []string{},
		AuthenticationProviderID: DefaultAuthProviderID, PasswordResetProviderID: DefaultPasswordResetProviderID,
		SyncPlayAccess: "CreateAndJoinGroups",
	}
}

func (p *UserPolicy) normalize() {
	fix := func(s *[]string) {
		if *s == nil {
			*s = []string{}
		}
	}
	fix(&p.BlockedTags)
	fix(&p.AllowedTags)
	fix(&p.BlockUnratedItems)
	fix(&p.EnableContentDeletionFromFolders)
	fix(&p.EnabledDevices)
	fix(&p.EnabledChannels)
	fix(&p.EnabledFolders)
	fix(&p.BlockedMediaFolders)
	fix(&p.BlockedChannels)
	if p.AccessSchedules == nil {
		p.AccessSchedules = []AccessSchedule{}
	}
	for _, ids := range []*[]string{&p.EnabledChannels, &p.EnabledFolders, &p.BlockedMediaFolders, &p.BlockedChannels} {
		out := (*ids)[:0]
		for _, id := range *ids {
			if n := FormatID(id); n != "" {
				out = append(out, n)
			}
		}
		*ids = out
	}
	if p.SyncPlayAccess == "" {
		p.SyncPlayAccess = "CreateAndJoinGroups"
	}
	if p.AuthenticationProviderID == "" {
		p.AuthenticationProviderID = DefaultAuthProviderID
	}
	if p.PasswordResetProviderID == "" {
		p.PasswordResetProviderID = DefaultPasswordResetProviderID
	}
}

// UserConfiguration ports MediaBrowser.Model/Configuration/UserConfiguration.cs.
type UserConfiguration struct {
	AudioLanguagePreference    *string  `json:"AudioLanguagePreference,omitempty"`
	PlayDefaultAudioTrack      bool     `json:"PlayDefaultAudioTrack"`
	SubtitleLanguagePreference *string  `json:"SubtitleLanguagePreference,omitempty"`
	DisplayMissingEpisodes     bool     `json:"DisplayMissingEpisodes"`
	GroupedFolders             []string `json:"GroupedFolders"`
	SubtitleMode               string   `json:"SubtitleMode"`
	DisplayCollectionsView     bool     `json:"DisplayCollectionsView"`
	EnableLocalPassword        bool     `json:"EnableLocalPassword"`
	OrderedViews               []string `json:"OrderedViews"`
	LatestItemsExcludes        []string `json:"LatestItemsExcludes"`
	MyMediaExcludes            []string `json:"MyMediaExcludes"`
	HidePlayedInLatest         bool     `json:"HidePlayedInLatest"`
	RememberAudioSelections    bool     `json:"RememberAudioSelections"`
	RememberSubtitleSelections bool     `json:"RememberSubtitleSelections"`
	EnableNextEpisodeAutoPlay  bool     `json:"EnableNextEpisodeAutoPlay"`
	CastReceiverID             *string  `json:"CastReceiverId,omitempty"`
}

// DefaultUserConfiguration is a new user's configuration.
func DefaultUserConfiguration() UserConfiguration {
	return UserConfiguration{PlayDefaultAudioTrack: true, GroupedFolders: []string{}, SubtitleMode: "Default",
		OrderedViews: []string{}, LatestItemsExcludes: []string{}, MyMediaExcludes: []string{}, HidePlayedInLatest: true,
		RememberAudioSelections: true, RememberSubtitleSelections: true, EnableNextEpisodeAutoPlay: true}
}

func (c *UserConfiguration) normalize() {
	for _, ids := range []*[]string{&c.GroupedFolders, &c.OrderedViews, &c.LatestItemsExcludes, &c.MyMediaExcludes} {
		out := []string{}
		for _, id := range *ids {
			if n := FormatID(id); n != "" {
				out = append(out, n)
			}
		}
		*ids = out
	}
	if c.SubtitleMode == "" {
		c.SubtitleMode = "Default"
	}
}

// ImageInfo ports Entities/ImageInfo.cs (a user's profile image).
type ImageInfo struct {
	Path         string
	LastModified time.Time
}

// User is a Jellyfin user (Entities/User.cs as the code uses it).
type User struct {
	ID                 string
	Name               string
	Password           string // PHC hash, "" = no password
	MustUpdatePassword bool
	InternalID         int64
	LastLoginDate      *time.Time
	LastActivityDate   *time.Time
	EnableAutoLogin    bool
	ProfileImage       *ImageInfo
	Policy             UserPolicy
	Configuration      UserConfiguration
}

// PermissionKind names (Enums/PermissionKind.cs).
const (
	PermIsAdministrator                 = "IsAdministrator"
	PermIsHidden                        = "IsHidden"
	PermIsDisabled                      = "IsDisabled"
	PermEnableSharedDeviceControl       = "EnableSharedDeviceControl"
	PermEnableRemoteAccess              = "EnableRemoteAccess"
	PermEnableLiveTvManagement          = "EnableLiveTvManagement"
	PermEnableLiveTvAccess              = "EnableLiveTvAccess"
	PermEnableMediaPlayback             = "EnableMediaPlayback"
	PermEnableAudioPlaybackTranscoding  = "EnableAudioPlaybackTranscoding"
	PermEnableVideoPlaybackTranscoding  = "EnableVideoPlaybackTranscoding"
	PermEnableContentDeletion           = "EnableContentDeletion"
	PermEnableContentDownloading        = "EnableContentDownloading"
	PermEnableSyncTranscoding           = "EnableSyncTranscoding"
	PermEnableMediaConversion           = "EnableMediaConversion"
	PermEnableAllDevices                = "EnableAllDevices"
	PermEnableAllChannels               = "EnableAllChannels"
	PermEnableAllFolders                = "EnableAllFolders"
	PermEnablePublicSharing             = "EnablePublicSharing"
	PermEnableRemoteControlOfOtherUsers = "EnableRemoteControlOfOtherUsers"
	PermEnablePlaybackRemuxing          = "EnablePlaybackRemuxing"
	PermForceRemoteSourceTranscoding    = "ForceRemoteSourceTranscoding"
	PermEnableCollectionManagement      = "EnableCollectionManagement"
	PermEnableSubtitleManagement        = "EnableSubtitleManagement"
	PermEnableLyricManagement           = "EnableLyricManagement"
)

// HasPermission is UserEntityExtensions.HasPermission.
func (u *User) HasPermission(kind string) bool {
	p := &u.Policy
	switch kind {
	case PermIsAdministrator:
		return p.IsAdministrator
	case PermIsHidden:
		return p.IsHidden
	case PermIsDisabled:
		return p.IsDisabled
	case PermEnableSharedDeviceControl:
		return p.EnableSharedDeviceControl
	case PermEnableRemoteAccess:
		return p.EnableRemoteAccess
	case PermEnableLiveTvManagement:
		return p.EnableLiveTvManagement
	case PermEnableLiveTvAccess:
		return p.EnableLiveTvAccess
	case PermEnableMediaPlayback:
		return p.EnableMediaPlayback
	case PermEnableAudioPlaybackTranscoding:
		return p.EnableAudioPlaybackTranscoding
	case PermEnableVideoPlaybackTranscoding:
		return p.EnableVideoPlaybackTranscoding
	case PermEnableContentDeletion:
		return p.EnableContentDeletion
	case PermEnableContentDownloading:
		return p.EnableContentDownloading
	case PermEnableSyncTranscoding:
		return p.EnableSyncTranscoding
	case PermEnableMediaConversion:
		return p.EnableMediaConversion
	case PermEnableAllDevices:
		return p.EnableAllDevices
	case PermEnableAllChannels:
		return p.EnableAllChannels
	case PermEnableAllFolders:
		return p.EnableAllFolders
	case PermEnablePublicSharing:
		return p.EnablePublicSharing
	case PermEnableRemoteControlOfOtherUsers:
		return p.EnableRemoteControlOfOtherUsers
	case PermEnablePlaybackRemuxing:
		return p.EnablePlaybackRemuxing
	case PermForceRemoteSourceTranscoding:
		return p.ForceRemoteSourceTranscoding
	case PermEnableCollectionManagement:
		return p.EnableCollectionManagement
	case PermEnableSubtitleManagement:
		return p.EnableSubtitleManagement
	case PermEnableLyricManagement:
		return p.EnableLyricManagement
	}
	return false
}

// IsAdmin reports the IsAdministrator permission.
func (u *User) IsAdmin() bool { return u != nil && u.Policy.IsAdministrator }

// IsDisabled reports the IsDisabled permission.
func (u *User) IsDisabled() bool { return u != nil && u.Policy.IsDisabled }

// HasPassword is DefaultAuthenticationProvider.HasPassword.
func (u *User) HasPassword() bool { return u.Password != "" }

// IsFolderGrouped is UserEntityExtensions.IsFolderGrouped.
func (u *User) IsFolderGrouped(id string) bool {
	id = FormatID(id)
	for _, g := range u.Configuration.GroupedFolders {
		if g == id {
			return true
		}
	}
	return false
}

// IsParentalScheduleAllowed is UserEntityExtensions.IsParentalScheduleAllowed
// (evaluated in UTC like upstream's DateTime.UtcNow overload).
func (u *User) IsParentalScheduleAllowed() bool {
	if len(u.Policy.AccessSchedules) == 0 {
		return true
	}
	now := time.Now().UTC()
	for _, s := range u.Policy.AccessSchedules {
		if scheduleAllows(s, now) {
			return true
		}
	}
	return false
}

func scheduleAllows(s AccessSchedule, date time.Time) bool {
	local := date.Local()
	hour := float64(local.Hour()) + float64(local.Minute())/60 + float64(local.Second())/3600
	return dayMatches(s.DayOfWeek, local.Weekday()) && hour >= s.StartHour && hour <= s.EndHour
}

func dayMatches(day string, w time.Weekday) bool {
	switch day {
	case "Everyday":
		return true
	case "Weekday":
		return w >= time.Monday && w <= time.Friday
	case "Weekend":
		return w == time.Saturday || w == time.Sunday
	}
	return strings.EqualFold(day, w.String())
}

// ---- storage ----

func init() {
	AddMigration("0002_core_users", `CREATE TABLE IF NOT EXISTS Users (
		Id TEXT PRIMARY KEY,
		Username TEXT NOT NULL,
		NormalizedUsername TEXT NOT NULL UNIQUE,
		Password TEXT,
		MustUpdatePassword INTEGER NOT NULL DEFAULT 0,
		InternalId INTEGER NOT NULL,
		LastLoginDate TEXT,
		LastActivityDate TEXT,
		EnableAutoLogin INTEGER NOT NULL DEFAULT 0,
		ProfileImagePath TEXT,
		ProfileImageLastModified TEXT,
		Policy TEXT NOT NULL,
		Configuration TEXT NOT NULL,
		RowVersion INTEGER NOT NULL DEFAULT 0)`)
}

type userRow struct {
	ID                       string  `json:"Id"`
	Username                 string  `json:"Username"`
	Password                 *string `json:"Password"`
	MustUpdatePassword       Bool    `json:"MustUpdatePassword"`
	InternalID               int64   `json:"InternalId"`
	LastLoginDate            *string `json:"LastLoginDate"`
	LastActivityDate         *string `json:"LastActivityDate"`
	EnableAutoLogin          Bool    `json:"EnableAutoLogin"`
	ProfileImagePath         *string `json:"ProfileImagePath"`
	ProfileImageLastModified *string `json:"ProfileImageLastModified"`
	Policy                   string  `json:"Policy"`
	Configuration            string  `json:"Configuration"`
}

const userCols = `Id, Username, Password, MustUpdatePassword, InternalId, LastLoginDate, LastActivityDate, EnableAutoLogin,
	ProfileImagePath, ProfileImageLastModified, Policy, Configuration`

func (r *userRow) toUser() *User {
	u := &User{ID: r.ID, Name: r.Username, MustUpdatePassword: bool(r.MustUpdatePassword), InternalID: r.InternalID,
		EnableAutoLogin: bool(r.EnableAutoLogin), Policy: DefaultUserPolicy(), Configuration: DefaultUserConfiguration()}
	if r.Password != nil {
		u.Password = *r.Password
	}
	parseOpt := func(s *string) *time.Time {
		if s == nil || *s == "" {
			return nil
		}
		t, err := ParseTime(*s)
		if err != nil {
			return nil
		}
		return &t
	}
	u.LastLoginDate = parseOpt(r.LastLoginDate)
	u.LastActivityDate = parseOpt(r.LastActivityDate)
	if r.ProfileImagePath != nil && *r.ProfileImagePath != "" {
		img := &ImageInfo{Path: *r.ProfileImagePath}
		if t := parseOpt(r.ProfileImageLastModified); t != nil {
			img.LastModified = *t
		}
		u.ProfileImage = img
	}
	_ = json.Unmarshal([]byte(r.Policy), &u.Policy)
	_ = json.Unmarshal([]byte(r.Configuration), &u.Configuration)
	u.Policy.normalize()
	u.Configuration.normalize()
	return u
}

var (
	userMu    sync.Mutex
	userCache = map[string]*User{}
)

func cacheUser(u *User) {
	if isolated {
		return
	}
	userMu.Lock()
	userCache[u.ID] = u
	userMu.Unlock()
}

func uncacheUser(id string) {
	userMu.Lock()
	delete(userCache, id)
	userMu.Unlock()
}

func copyUser(u *User) *User {
	if u == nil {
		return nil
	}
	c := *u
	c.Policy.AccessSchedules = append([]AccessSchedule(nil), u.Policy.AccessSchedules...)
	return &c
}

// GetUser returns the user with id (any GUID form), or nil.
func GetUser(id string) (*User, error) {
	id = FormatID(id)
	if id == "" || id == EmptyID {
		return nil, nil
	}
	if !isolated {
		userMu.Lock()
		u := userCache[id]
		userMu.Unlock()
		if u != nil {
			return copyUser(u), nil
		}
	}
	var row userRow
	ok, err := QueryOne(&row, `SELECT `+userCols+` FROM Users WHERE Id = ?`, id)
	if err != nil || !ok {
		return nil, err
	}
	u := row.toUser()
	cacheUser(u)
	return copyUser(u), nil
}

// GetUserByName finds a user by name, case-insensitively.
func GetUserByName(name string) (*User, error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil
	}
	var row userRow
	ok, err := QueryOne(&row, `SELECT `+userCols+` FROM Users WHERE NormalizedUsername = ?`, strings.ToUpper(name))
	if err != nil || !ok {
		return nil, err
	}
	u := row.toUser()
	cacheUser(u)
	return copyUser(u), nil
}

// Users returns every user ordered by name.
func Users() ([]*User, error) {
	var rows []userRow
	if err := QueryRows(&rows, `SELECT `+userCols+` FROM Users ORDER BY Username`); err != nil {
		return nil, err
	}
	out := make([]*User, 0, len(rows))
	for i := range rows {
		u := rows[i].toUser()
		cacheUser(u)
		out = append(out, copyUser(u))
	}
	return out, nil
}

// SaveUser writes every column of u (UserManager.UpdateUserAsync).
func SaveUser(u *User) error {
	u.Policy.normalize()
	u.Configuration.normalize()
	pol, _ := json.Marshal(u.Policy)
	conf, _ := json.Marshal(u.Configuration)
	var pw, last, act, imgPath, imgMod any
	if u.Password != "" {
		pw = u.Password
	}
	if u.LastLoginDate != nil {
		last = DBTime(*u.LastLoginDate)
	}
	if u.LastActivityDate != nil {
		act = DBTime(*u.LastActivityDate)
	}
	if u.ProfileImage != nil {
		imgPath = u.ProfileImage.Path
		imgMod = DBTime(u.ProfileImage.LastModified)
	}
	_, err := Exec(`INSERT INTO Users(`+userCols+`, NormalizedUsername) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(Id) DO UPDATE SET Username=excluded.Username, NormalizedUsername=excluded.NormalizedUsername, Password=excluded.Password,
		MustUpdatePassword=excluded.MustUpdatePassword, LastLoginDate=excluded.LastLoginDate, LastActivityDate=excluded.LastActivityDate,
		EnableAutoLogin=excluded.EnableAutoLogin, ProfileImagePath=excluded.ProfileImagePath,
		ProfileImageLastModified=excluded.ProfileImageLastModified, Policy=excluded.Policy, Configuration=excluded.Configuration,
		RowVersion=RowVersion+1`,
		u.ID, u.Name, pw, B(u.MustUpdatePassword), u.InternalID, last, act, B(u.EnableAutoLogin), imgPath, imgMod, string(pol), string(conf),
		strings.ToUpper(u.Name))
	if err != nil {
		return err
	}
	cacheUser(copyUser(u))
	return nil
}

// validUsername is ^(?!\s)[\w\ \-'._@+]+(?<!\s)$ (.NET \w is Unicode).
var validUsername = regexp.MustCompile(`^[\p{L}\p{Mn}\p{Nd}\p{Pc} \-'._@+]+$`)

// ValidateUsername is UserManager.ThrowIfInvalidUsername.
func ValidateUsername(name string) error {
	if name != "" && name[0] != ' ' && name[len(name)-1] != ' ' && validUsername.MatchString(name) {
		return nil
	}
	return BadRequest("Usernames can contain unicode symbols, numbers (0-9), dashes (-), underscores (_), apostrophes ('), periods (.) and at signs (@)")
}

// CreateUser is UserManager.CreateUserAsync.
func CreateUser(name string) (*User, error) {
	if err := ValidateUsername(name); err != nil {
		return nil, err
	}
	if existing, err := GetUserByName(name); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, BadRequest(fmt.Sprintf("A user with the name '%s' already exists.", name))
	}
	var max struct {
		N *int64 `json:"n"`
	}
	if _, err := QueryOne(&max, `SELECT MAX(InternalId) AS n FROM Users`); err != nil {
		return nil, err
	}
	next := int64(1)
	if max.N != nil {
		next = *max.N + 1
	}
	u := &User{ID: NewID(), Name: name, InternalID: next, Policy: DefaultUserPolicy(), Configuration: DefaultUserConfiguration()}
	if err := SaveUser(u); err != nil {
		return nil, err
	}
	if err := LogActivity(ActivityEntry{Name: fmt.Sprintf("User %s has been created", name), Type: "UserCreated", UserID: u.ID}); err != nil {
		return nil, err
	}
	return u, nil
}

var userDeletedHooks []func(string)

// OnUserDeleted registers cleanup for a deleted user (user data, etc.).
func OnUserDeleted(fn func(userID string)) { userDeletedHooks = append(userDeletedHooks, fn) }

// DeleteUser is UserManager.DeleteUserAsync.
func DeleteUser(id string) error {
	u, err := GetUser(id)
	if err != nil {
		return err
	}
	if u == nil {
		return NotFound("User not found")
	}
	users, err := Users()
	if err != nil {
		return err
	}
	if len(users) == 1 {
		return BadRequest(fmt.Sprintf("The user '%s' cannot be deleted because there must be at least one user in the system.", u.Name))
	}
	if u.IsAdmin() {
		admins := 0
		for _, x := range users {
			if x.IsAdmin() {
				admins++
			}
		}
		if admins == 1 {
			return BadRequest(fmt.Sprintf("The user '%s' cannot be deleted because there must be at least one admin user in the system.", u.Name))
		}
	}
	if _, err := Exec(`DELETE FROM Users WHERE Id = ?`, u.ID); err != nil {
		return err
	}
	uncacheUser(u.ID)
	for _, fn := range userDeletedHooks {
		fn(u.ID)
	}
	return LogActivity(ActivityEntry{Name: fmt.Sprintf("User %s has been deleted", u.Name), Type: "UserDeleted", UserID: EmptyID})
}

// RenameUser is UserManager.RenameUser.
func RenameUser(u *User, newName string) error {
	if err := ValidateUsername(newName); err != nil {
		return err
	}
	if strings.EqualFold(u.Name, newName) {
		return BadRequest("The new and old names must be different.")
	}
	if other, err := GetUserByName(newName); err != nil {
		return err
	} else if other != nil && other.ID != u.ID {
		return BadRequest(fmt.Sprintf("A user with the name '%s' already exists.", newName))
	}
	u.Name = newName
	return SaveUser(u)
}

// UpdateUserPolicy is UserManager.UpdatePolicyAsync.
func UpdateUserPolicy(u *User, p UserPolicy) error {
	switch p.LoginAttemptsBeforeLockout {
	case 0:
		p.LoginAttemptsBeforeLockout = 3
	}
	if p.BlockUnratedItems == nil {
		p.BlockUnratedItems = []string{}
	}
	u.Policy = p
	if err := SaveUser(u); err != nil {
		return err
	}
	devices, err := DevicesWhere("", u.ID)
	if err != nil {
		return err
	}
	for i := range devices {
		if !CanAccessDevice(u, devices[i].DeviceID) {
			if err := Logout(&devices[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// UpdateUserConfiguration is UserManager.UpdateConfigurationAsync.
func UpdateUserConfiguration(u *User, c UserConfiguration) error {
	cast := u.Configuration.CastReceiverID
	if c.CastReceiverID != nil && *c.CastReceiverID != "" {
		for _, app := range ServerConfig().CastReceiverApplications {
			if app.ID == *c.CastReceiverID {
				cast = c.CastReceiverID
			}
		}
	}
	c.CastReceiverID = cast
	u.Configuration = c
	return SaveUser(u)
}

// SetUserProfileImage records a user's profile image (path is a media
// path or blob key; the Images controller owns the bytes).
func SetUserProfileImage(userID, path string, modified time.Time) error {
	u, err := GetUser(userID)
	if err != nil || u == nil {
		return err
	}
	u.ProfileImage = &ImageInfo{Path: path, LastModified: modified.UTC()}
	return SaveUser(u)
}

// ClearUserProfileImage removes a user's profile image record.
func ClearUserProfileImage(userID string) error {
	u, err := GetUser(userID)
	if err != nil || u == nil {
		return err
	}
	u.ProfileImage = nil
	return SaveUser(u)
}

// ImageCacheTag is ImageProcessor.GetImageCacheTag(path, dateModified).
func ImageCacheTag(path string, modified time.Time) string {
	ticks := int64(0)
	if !modified.IsZero() {
		ticks = ToTicks(modified)
	}
	return MD5ID(path + strconv.FormatInt(ticks, 10))
}

// UserImageTag is the PrimaryImageTag of a user (nil without an image).
func UserImageTag(u *User) *string {
	if u == nil || u.ProfileImage == nil {
		return nil
	}
	t := ImageCacheTag(u.ProfileImage.Path, u.ProfileImage.LastModified)
	return &t
}

// ---- DTO ----

// UserDto ports MediaBrowser.Model/Dto/UserDto.cs.
type UserDto struct {
	Name                      string            `json:"Name,omitempty"`
	ServerID                  string            `json:"ServerId,omitempty"`
	ServerName                *string           `json:"ServerName,omitempty"`
	ID                        string            `json:"Id"`
	PrimaryImageTag           *string           `json:"PrimaryImageTag,omitempty"`
	HasPassword               bool              `json:"HasPassword"`
	HasConfiguredPassword     bool              `json:"HasConfiguredPassword"`
	HasConfiguredEasyPassword bool              `json:"HasConfiguredEasyPassword"`
	EnableAutoLogin           *bool             `json:"EnableAutoLogin,omitempty"`
	LastLoginDate             *Time             `json:"LastLoginDate,omitempty"`
	LastActivityDate          *Time             `json:"LastActivityDate,omitempty"`
	Configuration             UserConfiguration `json:"Configuration"`
	Policy                    UserPolicy        `json:"Policy"`
	PrimaryImageAspectRatio   *float64          `json:"PrimaryImageAspectRatio,omitempty"`
}

func timePtr(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	v := NewTime(*t)
	return &v
}

// UserDtoOf is UserManager.GetUserDto.
func UserDtoOf(u *User, remoteEndPoint string) UserDto {
	auto := u.EnableAutoLogin
	conf := u.Configuration
	if conf.SubtitleLanguagePreference == nil {
		empty := ""
		conf.SubtitleLanguagePreference = &empty
	}
	apps := ServerConfig().CastReceiverApplications
	conf.CastReceiverID = nil
	if len(apps) > 0 {
		id := apps[0].ID
		if u.Configuration.CastReceiverID != nil {
			for _, a := range apps {
				if a.ID == *u.Configuration.CastReceiverID {
					id = a.ID
				}
			}
		}
		conf.CastReceiverID = &id
	}
	pol := u.Policy
	pol.EnableLyricManagement = false // upstream GetUserDto never copies it
	return UserDto{
		Name: u.Name, ServerID: SystemID(), ID: u.ID, PrimaryImageTag: UserImageTag(u),
		HasPassword: u.HasPassword(), HasConfiguredPassword: u.HasPassword(), EnableAutoLogin: &auto,
		LastLoginDate: timePtr(u.LastLoginDate), LastActivityDate: timePtr(u.LastActivityDate),
		Configuration: conf, Policy: pol,
	}
}

// ---- passwords (Emby.Server.Implementations/Cryptography/CryptographyProvider.cs,
// MediaBrowser.Model/Cryptography/PasswordHash.cs) ----

const (
	pbkdf2Iterations = 210000
	pbkdf2Output     = 64
	pbkdf2Salt       = 16
)

// HashPassword creates a $PBKDF2-SHA512$iterations=210000$SALT$HASH string.
func HashPassword(password string) string {
	salt := make([]byte, pbkdf2Salt)
	_, _ = rand.Read(salt)
	for i := range salt { // GetNonZeroBytes
		for salt[i] == 0 {
			var b [1]byte
			_, _ = rand.Read(b[:])
			salt[i] = b[0]
		}
	}
	key := pbkdf2SHA512(password, salt, pbkdf2Iterations, pbkdf2Output)
	return "$PBKDF2-SHA512$iterations=" + strconv.Itoa(pbkdf2Iterations) + "$" +
		strings.ToUpper(hex.EncodeToString(salt)) + "$" + strings.ToUpper(hex.EncodeToString(key))
}

type passwordHash struct {
	id     string
	params map[string]string
	salt   []byte
	hash   []byte
}

func parsePasswordHash(s string) (*passwordHash, error) {
	if s == "" || s[0] != '$' {
		return nil, errors.New("hash string must start with a $")
	}
	parts := strings.Split(s[1:], "$")
	h := &passwordHash{id: parts[0], params: map[string]string{}}
	if h.id == "" {
		return nil, errors.New("hash string must contain a valid id")
	}
	rest := parts[1:]
	for _, seg := range rest {
		if seg == "" {
			return nil, errors.New("hash string contains an empty segment")
		}
	}
	if len(rest) > 0 && strings.Contains(rest[0], "=") {
		for _, p := range strings.Split(rest[0], ",") {
			k, v, ok := strings.Cut(p, "=")
			if !ok || k == "" || v == "" {
				return nil, errors.New("malformed parameter in password hash string")
			}
			h.params[k] = v
		}
		rest = rest[1:]
	}
	var err error
	switch len(rest) {
	case 0:
	case 1:
		h.hash, err = hex.DecodeString(rest[0])
	case 2:
		if h.salt, err = hex.DecodeString(rest[0]); err == nil {
			h.hash, err = hex.DecodeString(rest[1])
		}
	default:
		return nil, errors.New("hash string contains too many segments")
	}
	return h, err
}

// verifyPassword returns (ok, needsRehash).
func verifyPassword(stored, password string) (bool, bool) {
	h, err := parsePasswordHash(stored)
	if err != nil {
		return false, false
	}
	iter, err := strconv.Atoi(h.params["iterations"])
	if err != nil || iter <= 0 {
		return false, false
	}
	var key []byte
	switch h.id {
	case "PBKDF2":
		key, _ = pbkdf2.Key(sha1.New, password, h.salt, iter, 32)
	case "PBKDF2-SHA512":
		key = pbkdf2SHA512(password, h.salt, iter, pbkdf2Output)
	default:
		return false, false
	}
	ok := subtle.ConstantTimeCompare(key, h.hash) == 1
	return ok, ok && (h.id != "PBKDF2-SHA512" || iter != pbkdf2Iterations)
}

// SetPassword is DefaultAuthenticationProvider.ChangePassword ("" clears it).
func SetPassword(u *User, password string) {
	if password == "" {
		u.Password = ""
		return
	}
	u.Password = HashPassword(password)
}

// AuthenticateUser is UserManager.AuthenticateUser (local provider only).
//
// Deviations from upstream, all for a sandboxed server whose password
// hashing blocks every other call:
//   - failures are throttled per client address and per user name (known
//     or unknown) before any hashing (loginguard.go);
//   - a user without a password cannot sign in until the startup wizard is
//     complete, so nobody can take a token for the wizard's default admin;
//   - LoginAttemptsBeforeLockout never disables the last enabled
//     administrator (the throttle still applies to it).
func AuthenticateUser(username, password, remoteEndPoint string, isUserSession bool) (*User, error) {
	if strings.TrimSpace(username) == "" {
		return nil, BadRequest("username")
	}
	if loginBlocked(username, remoteEndPoint) > 0 {
		return nil, errLoginThrottled()
	}
	u, err := GetUserByName(username)
	if err != nil {
		return nil, err
	}
	if u == nil {
		recordLoginFailure(username, remoteEndPoint)
		return nil, Unauthorized("Invalid username or password entered.")
	}
	success := false
	if !u.HasPassword() && password == "" {
		success = IsSetupComplete()
	} else if u.HasPassword() {
		ok, rehash := verifyPassword(u.Password, password)
		success = ok
		if ok && rehash {
			SetPassword(u, password)
		}
	}
	if u.IsDisabled() {
		if !success {
			recordLoginFailure(username, remoteEndPoint)
		}
		return nil, Forbidden(fmt.Sprintf("The %s account is currently disabled. Please consult with your administrator.", u.Name))
	}
	if !u.HasPermission(PermEnableRemoteAccess) && !IsLocalAddress(remoteEndPoint) {
		return nil, Forbidden("Forbidden.")
	}
	if !u.IsParentalScheduleAllowed() {
		return nil, Forbidden("User is not allowed access at this time.")
	}
	if success {
		now := time.Now().UTC()
		if isUserSession {
			u.LastActivityDate = &now
			u.LastLoginDate = &now
		}
		u.Policy.InvalidLoginAttemptCount = 0
		if err := SaveUser(u); err != nil {
			return nil, err
		}
		clearLoginFailures(username, remoteEndPoint)
		return u, nil
	}
	recordLoginFailure(username, remoteEndPoint)
	u.Policy.InvalidLoginAttemptCount++
	if max := u.Policy.LoginAttemptsBeforeLockout; max > 0 && u.Policy.InvalidLoginAttemptCount >= max {
		if isLastEnabledAdmin(u) {
			_ = LogActivity(ActivityEntry{Name: fmt.Sprintf("User %s reached the lockout limit; the last administrator is throttled instead of disabled", u.Name),
				Type: "UserLockedOut", UserID: u.ID, Severity: "Warning"})
		} else {
			u.Policy.IsDisabled = true
			_ = LogActivity(ActivityEntry{Name: fmt.Sprintf("User %s has been locked out", u.Name), Type: "UserLockedOut", UserID: u.ID, Severity: "Error"})
		}
	}
	if err := SaveUser(u); err != nil {
		return nil, err
	}
	return nil, nil
}

// EnsureDefaultUser is UserManager.InitializeAsync: the first start creates
// an administrator the startup wizard renames.
func EnsureDefaultUser() error {
	var n struct {
		N int `json:"n"`
	}
	if _, err := QueryOne(&n, `SELECT COUNT(*) AS n FROM Users`); err != nil {
		return err
	}
	if n.N > 0 {
		return nil
	}
	u := &User{ID: NewID(), Name: "MyJellyfinUser", InternalID: 1, Policy: DefaultUserPolicy(), Configuration: DefaultUserConfiguration()}
	u.Policy.IsAdministrator = true
	u.Policy.EnableContentDeletion = true
	u.Policy.EnableRemoteControlOfOtherUsers = true
	return SaveUser(u)
}

func init() {
	OnStartup(func() error {
		userMu.Lock()
		userCache = map[string]*User{}
		userMu.Unlock()
		return EnsureDefaultUser()
	})
}

// ---- request helpers ----

// CurrentUser returns the authenticated user, or nil for API keys and
// anonymous callers.
func CurrentUser(c *Ctx) (*User, error) {
	if c.Auth == nil || c.Auth.UserID == "" {
		return nil, nil
	}
	if c.user != nil {
		return copyUser(c.user), nil
	}
	u, err := GetUser(c.Auth.UserID)
	if err != nil {
		return nil, err
	}
	c.user = u
	return copyUser(u), nil
}

// RequireUser is CurrentUser that fails with 401 when there is no user.
func RequireUser(c *Ctx) (*User, error) {
	u, err := CurrentUser(c)
	if err == nil && u == nil {
		err = Unauthorized("Unauthorized")
	}
	return u, err
}

// UserIDFor is RequestHelpers.GetUserId: an empty id means the caller;
// another user's id requires an administrator. Returns "" for an API key
// without an explicit user.
func UserIDFor(c *Ctx, userID string) (string, error) {
	caller := ""
	if c.Auth != nil {
		caller = c.Auth.UserID
	}
	if IsEmptyID(userID) {
		return caller, nil
	}
	id := FormatID(userID)
	if id != caller && (c.Auth == nil || !c.Auth.IsAdmin) {
		return "", Forbidden("Forbidden")
	}
	return id, nil
}

// UserFor resolves and loads the user a request acts for (see UserIDFor).
// It returns nil (no error) when no user applies (API key, no userId).
func UserFor(c *Ctx, userID string) (*User, error) {
	id, err := UserIDFor(c, userID)
	if err != nil || id == "" {
		return nil, err
	}
	u, err := GetUser(id)
	if err == nil && u == nil {
		err = NotFound("User not found")
	}
	return u, err
}
