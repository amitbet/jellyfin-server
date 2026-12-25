package library

import (
	"github.com/amitbet/jellyfin-server/server/jf"
	"github.com/amitbet/jellyfin-server/server/model"
)

// mediaBatchItems keeps a batch's rows far below the host's limit of
// 10 000 per query.
const mediaBatchItems = 100

// MediaBatch holds what the media sources of a page of items need, read
// with a few queries instead of four per item. Each lookup reports false
// for items it does not hold (all of them for a nil batch, and alternate
// versions outside the page); those are then queried one by one.
type MediaBatch struct {
	streams     map[string][]model.MediaStream
	attachments map[string][]model.MediaAttachment
	segments    map[string]bool
	userID      string
	userData    map[string]*UserItemData
}

// Streams returns a copy of the item's streams.
func (b *MediaBatch) Streams(itemID string) ([]model.MediaStream, bool) {
	if b == nil {
		return nil, false
	}
	streams, ok := b.streams[NormalizeID(itemID)]
	return append([]model.MediaStream{}, streams...), ok
}

func (b *MediaBatch) Attachments(itemID string) ([]model.MediaAttachment, bool) {
	if b == nil {
		return nil, false
	}
	attachments, ok := b.attachments[NormalizeID(itemID)]
	return attachments, ok
}

// HasSegments reports whether the item has media segments.
func (b *MediaBatch) HasSegments(itemID string) (has, ok bool) {
	if b == nil {
		return false, false
	}
	has, ok = b.segments[NormalizeID(itemID)]
	return has, ok
}

func (b *MediaBatch) UserData(userID string, it *Item) (*UserItemData, bool) {
	if b == nil || NormalizeID(userID) != b.userID {
		return nil, false
	}
	d := b.userData[it.ID]
	return d, d != nil
}

// loadMediaBatch reads the streams of a page's items and, with sources,
// the rest of what their media sources need. A failed query leaves its
// items to the single lookups.
func loadMediaBatch(items []*Item, sources bool) *MediaBatch {
	b := &MediaBatch{streams: map[string][]model.MediaStream{}, attachments: map[string][]model.MediaAttachment{}, segments: map[string]bool{}}
	var ids []string
	for _, it := range items {
		if HasMediaSources(it.Kind) {
			ids = append(ids, NormalizeID(it.ID))
		}
	}
	if len(ids) < 2 {
		return nil
	}
	for start := 0; start < len(ids); start += mediaBatchItems {
		batch := ids[start:min(start+mediaBatchItems, len(ids))]
		ph, args := inList(batch)
		var streams []streamRow
		if jf.QueryRows(&streams, `SELECT `+streamCols+` FROM MediaStreamInfos WHERE ItemId IN (`+ph+`) ORDER BY ItemId, StreamIndex`, args...) == nil {
			for _, id := range batch {
				b.streams[id] = nil
			}
			for i := range streams {
				id := streams[i].ItemId
				b.streams[id] = append(b.streams[id], streams[i].toStream())
			}
		}
		if !sources {
			continue
		}
		var attachments []attachmentRow
		if jf.QueryRows(&attachments, `SELECT `+attachmentCols+` FROM AttachmentStreamInfos WHERE ItemId IN (`+ph+`) ORDER BY ItemId, "Index"`, args...) == nil {
			for _, id := range batch {
				b.attachments[id] = nil
			}
			for i := range attachments {
				id := attachments[i].ItemId
				b.attachments[id] = append(b.attachments[id], attachments[i].toAttachment())
			}
		}
		var segments []struct{ ItemId string }
		if jf.QueryRows(&segments, `SELECT DISTINCT ItemId FROM MediaSegments WHERE ItemId IN (`+ph+`)`, args...) == nil {
			for _, id := range batch {
				b.segments[id] = false
			}
			for _, s := range segments {
				b.segments[s.ItemId] = true
			}
		}
	}
	return b
}

// lyrics returns which of a page's songs have lyrics.
func lyrics(items []*Item) map[string]bool {
	out := map[string]bool{}
	var ids []string
	for _, it := range items {
		if it.Kind == model.KindAudio {
			ids = append(ids, NormalizeID(it.ID))
		}
	}
	for start := 0; start < len(ids); start += 400 {
		batch := ids[start:min(start+400, len(ids))]
		ph, args := inList(batch)
		var rows []struct{ ItemId string }
		if jf.QueryRows(&rows, `SELECT DISTINCT ItemId FROM MediaStreamInfos WHERE StreamType = 5 AND ItemId IN (`+ph+`)`, args...) != nil {
			continue
		}
		for _, id := range batch {
			out[id] = false
		}
		for _, r := range rows {
			out[r.ItemId] = true
		}
	}
	return out
}
