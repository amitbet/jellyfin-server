// Request helpers shared by the library controllers: Jellyfin.Api/Helpers/
// RequestHelpers.cs (GetOrderBy, GetUserId), Extensions/DtoExtensions.cs
// (AddClientFields, AddAdditionalDtoOptions) and the comma / pipe
// delimited model binders.
package library

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/amitbet/dynapp-agent/wasmserver"
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

func init() {
	Publish = func(messageType string, data any, userID string) {
		ev := jf.Event{Type: messageType, Data: data}
		if userID != "" {
			ev.UserIDs = []string{userID}
		}
		_ = jf.Publish(ev)
	}
}

// rawQuery returns every raw value of a query parameter (any case).
func rawQuery(c *jf.Ctx, name string) []string {
	var out []string
	for k, vs := range c.Req.QueryAll {
		if strings.EqualFold(k, name) {
			out = append(out, vs...)
		}
	}
	if len(out) == 0 {
		if v := c.Query(name); v != "" {
			out = []string{v}
		}
	}
	return out
}

// pipeList is PipeDelimitedCollectionModelBinder.
func pipeList(c *jf.Ctx, name string) []string {
	var out []string
	for _, v := range rawQuery(c, name) {
		for _, p := range strings.Split(v, "|") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// idList parses a comma-delimited Guid list (invalid ids are skipped).
func idList(c *jf.Ctx, name string) []string {
	var out []string
	for _, v := range c.QueryAll(name) {
		if id := NormalizeID(v); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// enumList parses a comma-delimited enum list against values.
func enumList(c *jf.Ctx, name string, values []string) []string {
	var out []string
	for _, v := range c.QueryAll(name) {
		if n := model.EnumName(values, v); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func kindList(c *jf.Ctx, name string) []string { return enumList(c, name, model.BaseItemKinds) }

func intList(c *jf.Ctx, name string) []int {
	var out []int
	for _, v := range c.QueryAll(name) {
		if n, err := strconv.Atoi(v); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func qInt(c *jf.Ctx, name string) *int {
	if n, err := strconv.Atoi(strings.TrimSpace(c.Query(name))); err == nil {
		return &n
	}
	return nil
}

func qFloat(c *jf.Ctx, name string) *float64 {
	if f, err := strconv.ParseFloat(strings.TrimSpace(c.Query(name)), 64); err == nil {
		return &f
	}
	return nil
}

func qDate(c *jf.Ctx, name string) *time.Time {
	if v := c.Query(name); v != "" {
		if t, ok := model.ParseDate(v); ok {
			return &t
		}
	}
	return nil
}

func qBoolDefault(c *jf.Ctx, name string, def bool) bool {
	if b := c.QueryBool(name); b != nil {
		return *b
	}
	return def
}

// qID returns a Guid query/route value ("" when absent or invalid).
func qID(c *jf.Ctx, name string) string {
	if v := c.Param(name); v != "" {
		return NormalizeID(v)
	}
	return NormalizeID(c.Query(name))
}

// routeID parses a required Guid route value (400 when malformed).
func routeID(c *jf.Ctx, name string) (string, error) {
	id := NormalizeID(c.Param(name))
	if id == "" {
		return "", jf.BadRequest("The value '" + c.Param(name) + "' is not valid.")
	}
	return id, nil
}

// orderBy is RequestHelpers.GetOrderBy.
func orderBy(c *jf.Ctx) []model.OrderBy {
	sortBy := enumList(c, "sortBy", model.ItemSortByValues)
	orders := enumList(c, "sortOrder", []string{model.Ascending, model.Descending})
	if len(sortBy) == 0 {
		return nil
	}
	out := make([]model.OrderBy, len(sortBy))
	def := model.Ascending
	if len(orders) > 0 {
		def = orders[0]
	}
	for i, s := range sortBy {
		o := def
		if i < len(orders) {
			o = orders[i]
		}
		out[i] = model.OrderBy{SortBy: s, Order: o}
	}
	return out
}

// dtoOptions builds DtoOptions { Fields = fields }.AddClientFields(User)
// .AddAdditionalDtoOptions(enableImages, enableUserData, imageTypeLimit,
// enableImageTypes) from the request.
func dtoOptions(c *jf.Ctx) model.DtoOptions {
	opts := model.NewDtoOptions(false)
	opts.Fields = enumList(c, "fields", model.ItemFieldValues)
	if opts.Fields == nil {
		opts.Fields = []string{}
	}
	addClientFields(c, &opts)
	opts.EnableImages = qBoolDefault(c, "enableImages", true)
	if n := qInt(c, "imageTypeLimit"); n != nil {
		opts.ImageTypeLimit = *n
	}
	if b := c.QueryBool("enableUserData"); b != nil {
		opts.EnableUserData = *b
	}
	if types := enumList(c, "enableImageTypes", model.ImageTypeNames); len(types) > 0 {
		opts.ImageTypes = types
	}
	return opts
}

// addClientFields is DtoExtensions.AddClientFields.
func addClientFields(c *jf.Ctx, opts *model.DtoOptions) {
	client := ""
	if c.Auth != nil {
		client = strings.ToLower(c.Auth.Client)
	}
	if client == "" {
		return
	}
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(client, x) {
				return true
			}
		}
		return false
	}
	if !opts.ContainsField("RecursiveItemCount") && has("kodi", "wmc", "media center", "classic") {
		opts.Fields = append(opts.Fields, "RecursiveItemCount")
	}
	if !opts.ContainsField("ChildCount") && has("kodi", "wmc", "media center", "classic", "roku", "samsung", "androidtv") {
		opts.Fields = append(opts.Fields, "ChildCount")
	}
}

// userFor resolves the userId (query or route) the request acts for.
func userFor(c *jf.Ctx) (*jf.User, error) {
	id := c.Param("userId")
	if id == "" {
		id = c.Query("userId")
	}
	return jf.UserFor(c, id)
}

// requireUserFor is userFor with 404 when no user applies.
func requireUserFor(c *jf.Ctx) (*jf.User, error) {
	u, err := userFor(c)
	if err == nil && u == nil {
		err = jf.NotFound("User not found")
	}
	return u, err
}

// itemForUser is LibraryManager.GetItemById<T>(id, user): 404 when missing
// or not visible to the user standalone (IsVisibleStandalone: parents and
// library access included). A nil user is an API key.
func itemForUser(id string, u *jf.User) (*Item, error) {
	it, err := GetItem(id)
	if err != nil {
		return nil, err
	}
	if it == nil || !IsVisibleStandalone(it, u) {
		return nil, jf.NotFound("Item not found")
	}
	return it, nil
}

// resultOf writes a QueryResult<BaseItemDto>.
func resultOf(items []model.BaseItemDto, total int, startIndex *int) (*wasmserver.Response, error) {
	if items == nil {
		items = []model.BaseItemDto{}
	}
	start := 0
	if startIndex != nil {
		start = *startIndex
	}
	return jf.JSON(model.QueryResult[model.BaseItemDto]{Items: items, TotalRecordCount: total, StartIndex: start})
}

// dtoResult converts items and writes the QueryResult.
func dtoResult(items []*Item, total int, startIndex *int, opts model.DtoOptions, u *jf.User) (*wasmserver.Response, error) {
	dtos, err := ToDtos(items, opts, u)
	if err != nil {
		return nil, err
	}
	return resultOf(dtos, total, startIndex)
}

func uid(u *jf.User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

// route registers a handler (shorthand).
func route(method, pattern string, policy jf.Policy, h jf.HandlerFunc) {
	jf.Route(method, pattern, policy, h)
}

// noContent is 204.
func noContent() (*wasmserver.Response, error) { return jf.NoContent() }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func fmtSscan(s string, n *int64) (int, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err == nil {
		*n = v
	}
	return 1, err
}
