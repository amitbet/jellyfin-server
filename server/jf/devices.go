// Devices, access tokens and API keys: port of
// Jellyfin.Server.Implementations/Devices/DeviceManager.cs and
// Jellyfin.Server.Implementations/Security/AuthenticationManager.cs
// (EF entities Device, DeviceOptions, ApiKey with the same columns).
package jf

import (
	"strings"
	"time"
)

func init() {
	AddMigration("0004_core_devices",
		`CREATE TABLE IF NOT EXISTS Devices (Id INTEGER PRIMARY KEY AUTOINCREMENT, UserId TEXT NOT NULL,
			AccessToken TEXT NOT NULL UNIQUE, AppName TEXT NOT NULL, AppVersion TEXT NOT NULL, DeviceName TEXT NOT NULL,
			DeviceId TEXT NOT NULL, IsActive INTEGER NOT NULL DEFAULT 0, DateCreated TEXT NOT NULL,
			DateModified TEXT NOT NULL, DateLastActivity TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS IX_Devices_DeviceId ON Devices(DeviceId)`,
		`CREATE INDEX IF NOT EXISTS IX_Devices_UserId_DeviceId ON Devices(UserId, DeviceId)`,
		`CREATE TABLE IF NOT EXISTS DeviceOptions (Id INTEGER PRIMARY KEY AUTOINCREMENT, DeviceId TEXT NOT NULL UNIQUE, CustomName TEXT)`,
		`CREATE TABLE IF NOT EXISTS ApiKeys (Id INTEGER PRIMARY KEY AUTOINCREMENT, DateCreated TEXT NOT NULL,
			DateLastActivity TEXT NOT NULL, Name TEXT NOT NULL, AccessToken TEXT NOT NULL UNIQUE)`)
}

// Device is Entities/Security/Device.cs (an access token).
type Device struct {
	ID               int64  `json:"Id"`
	UserID           string `json:"UserId"`
	AccessToken      string `json:"AccessToken"`
	AppName          string `json:"AppName"`
	AppVersion       string `json:"AppVersion"`
	DeviceName       string `json:"DeviceName"`
	DeviceID         string `json:"DeviceId"`
	IsActive         Bool   `json:"IsActive"`
	DateCreated      string `json:"DateCreated"`
	DateModified     string `json:"DateModified"`
	DateLastActivity string `json:"DateLastActivity"`
}

const deviceCols = `Id, UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity`

// LastActivity parses DateLastActivity.
func (d *Device) LastActivity() time.Time { t, _ := ParseTime(d.DateLastActivity); return t }

// DeviceByToken finds the device row for an access token.
func DeviceByToken(token string) (*Device, error) {
	var d Device
	ok, err := QueryOne(&d, `SELECT `+deviceCols+` FROM Devices WHERE AccessToken = ?`, token)
	if err != nil || !ok {
		return nil, err
	}
	return &d, nil
}

// DevicesWhere lists devices with an optional filter (DeviceQuery).
func DevicesWhere(deviceID, userID string) ([]Device, error) {
	sql := `SELECT ` + deviceCols + ` FROM Devices WHERE 1=1`
	var args []any
	if deviceID != "" {
		sql += ` AND DeviceId = ?`
		args = append(args, deviceID)
	}
	if userID != "" {
		sql += ` AND UserId = ?`
		args = append(args, FormatID(userID))
	}
	sql += ` ORDER BY DateLastActivity DESC, DeviceId`
	var out []Device
	err := QueryRows(&out, sql, args...)
	return out, err
}

// CreateDevice stores a new access token for user on a device.
func CreateDevice(userID, app, appVersion, deviceName, deviceID string) (*Device, error) {
	now := DBTime(time.Now())
	d := &Device{UserID: FormatID(userID), AccessToken: NewID(), AppName: app, AppVersion: appVersion,
		DeviceName: deviceName, DeviceID: deviceID, DateCreated: now, DateModified: now, DateLastActivity: now}
	res, err := Exec(`INSERT INTO Devices(UserId, AccessToken, AppName, AppVersion, DeviceName, DeviceId, IsActive, DateCreated, DateModified, DateLastActivity)
		VALUES(?,?,?,?,?,?,0,?,?,?)`, d.UserID, d.AccessToken, d.AppName, d.AppVersion, d.DeviceName, d.DeviceID, now, now, now)
	if err != nil {
		return nil, err
	}
	d.ID = res.LastInsertRowid
	return d, nil
}

// UpdateDevice saves name/version/activity changes.
func UpdateDevice(d *Device) error {
	d.DateModified = DBTime(time.Now())
	_, err := Exec(`UPDATE Devices SET AppName=?, AppVersion=?, DeviceName=?, DateModified=?, DateLastActivity=? WHERE Id=?`,
		d.AppName, d.AppVersion, d.DeviceName, d.DateModified, d.DateLastActivity, d.ID)
	return err
}

// Logout is SessionManager.Logout(Device): deletes the token and ends
// the sessions on that device.
func Logout(d *Device) error {
	if _, err := Exec(`DELETE FROM Devices WHERE Id = ?`, d.ID); err != nil {
		return err
	}
	var rows []struct {
		ID string `json:"Id"`
	}
	if err := QueryRows(&rows, `SELECT Id FROM _Sessions WHERE DeviceId = ? COLLATE NOCASE`, d.DeviceID); err != nil {
		return err
	}
	for _, r := range rows {
		_ = EndSession(r.ID)
	}
	return nil
}

// LogoutToken is SessionManager.Logout(accessToken).
func LogoutToken(token string) error {
	d, err := DeviceByToken(token)
	if err != nil || d == nil {
		return err
	}
	return Logout(d)
}

// RevokeUserTokens logs out every token of userID except keepToken.
func RevokeUserTokens(userID, keepToken string) error {
	devs, err := DevicesWhere("", userID)
	if err != nil {
		return err
	}
	for i := range devs {
		if !strings.EqualFold(devs[i].AccessToken, keepToken) {
			if err := Logout(&devs[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeviceOptions is Entities/Security/DeviceOptions.cs (DeviceOptionsDto).
type DeviceOptions struct {
	ID         int64   `json:"Id"`
	DeviceID   string  `json:"DeviceId"`
	CustomName *string `json:"CustomName,omitempty"`
}

// GetDeviceOptions returns the options row for a device id, or nil.
func GetDeviceOptions(deviceID string) (*DeviceOptions, error) {
	var o DeviceOptions
	ok, err := QueryOne(&o, `SELECT Id, DeviceId, CustomName FROM DeviceOptions WHERE DeviceId = ?`, deviceID)
	if err != nil || !ok {
		return nil, err
	}
	return &o, nil
}

// UpdateDeviceOptions is DeviceManager.UpdateDeviceOptions.
func UpdateDeviceOptions(deviceID string, customName *string) error {
	_, err := Exec(`INSERT INTO DeviceOptions(DeviceId, CustomName) VALUES(?, ?)
		ON CONFLICT(DeviceId) DO UPDATE SET CustomName = excluded.CustomName`, deviceID, customName)
	if err != nil {
		return err
	}
	// DeviceManager.DeviceOptionsUpdated → SessionManager updates names.
	var rows []sessionRow
	if err := QueryRows(&rows, `SELECT Data FROM _Sessions WHERE DeviceId = ?`, deviceID); err != nil {
		return err
	}
	for _, r := range rows {
		s := decodeSession(r.Data)
		if s == nil {
			continue
		}
		if customName != nil && *customName != "" {
			s.DeviceName, s.HasCustomDeviceName = *customName, true
		} else {
			s.HasCustomDeviceName = false
		}
		_ = storeSession(s)
	}
	return nil
}

// CanAccessDevice is DeviceManager.CanAccessDevice.
func CanAccessDevice(u *User, deviceID string) bool {
	if u == nil || deviceID == "" {
		return false
	}
	if u.HasPermission(PermEnableAllDevices) || u.IsAdmin() {
		return true
	}
	for _, d := range u.Policy.EnabledDevices {
		if strings.EqualFold(d, deviceID) {
			return true
		}
	}
	caps, _ := savedCapabilities(deviceID)
	persistent := true
	if caps != nil {
		persistent = caps.SupportsPersistentIdentifier
	}
	return !persistent
}

// DeviceInfoDto ports MediaBrowser.Model/Dto/DeviceInfoDto.cs.
type DeviceInfoDto struct {
	Name             *string            `json:"Name,omitempty"`
	CustomName       *string            `json:"CustomName,omitempty"`
	AccessToken      *string            `json:"AccessToken,omitempty"`
	ID               *string            `json:"Id,omitempty"`
	LastUserName     *string            `json:"LastUserName,omitempty"`
	AppName          *string            `json:"AppName,omitempty"`
	AppVersion       *string            `json:"AppVersion,omitempty"`
	LastUserID       *string            `json:"LastUserId,omitempty"`
	DateLastActivity *Time              `json:"DateLastActivity,omitempty"`
	Capabilities     ClientCapabilities `json:"Capabilities"`
	IconURL          *string            `json:"IconUrl,omitempty"`
}

func strp(s string) *string { return &s }

// DeviceInfoOf is DeviceManager.ToDeviceInfo + ToDeviceInfoDto.
func DeviceInfoOf(d *Device) (*DeviceInfoDto, error) {
	u, err := GetUser(d.UserID)
	if err != nil {
		return nil, err
	}
	caps, _ := savedCapabilities(d.DeviceID)
	if caps == nil {
		caps = &ClientCapabilities{SupportsPersistentIdentifier: true}
	}
	if caps.PlayableMediaTypes == nil {
		caps.PlayableMediaTypes = []string{}
	}
	if caps.SupportedCommands == nil {
		caps.SupportedCommands = []string{}
	}
	t := NewTime(d.LastActivity())
	dto := &DeviceInfoDto{Name: strp(d.DeviceName), ID: strp(d.DeviceID), AppName: strp(d.AppName),
		AppVersion: strp(d.AppVersion), LastUserID: strp(d.UserID), DateLastActivity: &t, Capabilities: *caps, IconURL: caps.IconURL}
	if u != nil {
		dto.LastUserName = strp(u.Name)
	}
	if o, _ := GetDeviceOptions(d.DeviceID); o != nil {
		dto.CustomName = o.CustomName
	}
	return dto, nil
}

// ApiKey is Entities/Security/ApiKey.cs.
type ApiKey struct {
	ID               int64  `json:"Id"`
	DateCreated      string `json:"DateCreated"`
	DateLastActivity string `json:"DateLastActivity"`
	Name             string `json:"Name"`
	AccessToken      string `json:"AccessToken"`
}

// APIKeyByToken returns the API key with this token, or nil.
func APIKeyByToken(token string) (*ApiKey, error) {
	var k ApiKey
	ok, err := QueryOne(&k, `SELECT Id, DateCreated, DateLastActivity, Name, AccessToken FROM ApiKeys WHERE AccessToken = ?`, token)
	if err != nil || !ok {
		return nil, err
	}
	return &k, nil
}

// APIKeys lists every key.
func APIKeys() ([]ApiKey, error) {
	var out []ApiKey
	err := QueryRows(&out, `SELECT Id, DateCreated, DateLastActivity, Name, AccessToken FROM ApiKeys ORDER BY Id`)
	return out, err
}

// CreateAPIKey is AuthenticationManager.CreateApiKey.
func CreateAPIKey(name string) (*ApiKey, error) {
	now := DBTime(time.Now())
	k := &ApiKey{Name: name, AccessToken: NewID(), DateCreated: now, DateLastActivity: now}
	res, err := Exec(`INSERT INTO ApiKeys(DateCreated, DateLastActivity, Name, AccessToken) VALUES(?,?,?,?)`, now, now, name, k.AccessToken)
	if err != nil {
		return nil, err
	}
	k.ID = res.LastInsertRowid
	return k, nil
}

// DeleteAPIKey is AuthenticationManager.DeleteApiKey.
func DeleteAPIKey(token string) error {
	_, err := Exec(`DELETE FROM ApiKeys WHERE AccessToken = ?`, token)
	return err
}
