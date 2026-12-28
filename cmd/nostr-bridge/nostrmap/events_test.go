package nostrmap

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"github.com/nakatanakatana/mytools/cmd/nostr-bridge/source"
)

var testSeed = []byte("01234567890123456789012345678901")

const replaceableTestTimestamp nostr.Timestamp = 123

func TestOwnerFollowEventContainsBothProviders(t *testing.T) {
	owner := source.ActorIdentity{Provider: "bridge-owner", ID: "home"}
	follows := source.IdentitySet{
		{Provider: "bluesky", ID: "did:plc:alice"}:                     {},
		{Provider: "mastodon", ID: "https://social.example/users/bob"}: {},
	}
	event, err := FollowEvent(testSeed, owner, follows, replaceableTestTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	assertPTagsForIdentities(t, event.Tags, follows)
	assertReplaceableTimestamp(t, event)
}

func assertPTagsForIdentities(t *testing.T, tags nostr.Tags, identities source.IdentitySet) {
	t.Helper()
	for identity := range identities {
		key, err := DeriveActorKey(testSeed, identity)
		if err != nil {
			t.Fatal(err)
		}
		if tags.FindWithValue("p", key.Public().Hex()) == nil {
			t.Errorf("p tag for %#v missing from %#v", identity, tags)
		}
	}
}

func TestProfileEventMapsBlueskyProfileAndSignsIt(t *testing.T) {
	profile := source.Profile{Identity: blueskyIdentity("did:plc:alice"), DisplayName: "Alice", Description: "Hello", AvatarURL: "https://example.com/a.png", ProfileURL: "https://bsky.app/profile/alice.bsky.social"}
	event, err := ProfileEvent(testSeed, profile, replaceableTestTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != nostr.KindProfileMetadata || !event.VerifySignature() {
		t.Fatalf("profile event = %#v", event)
	}
	assertReplaceableTimestamp(t, event)
	var content map[string]string
	if err := json.Unmarshal([]byte(event.Content), &content); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"name": "Alice", "about": "Hello", "picture": "https://example.com/a.png", "website": "https://bsky.app/profile/alice.bsky.social"} {
		if content[key] != want {
			t.Errorf("profile content[%q] = %q, want %q", key, content[key], want)
		}
	}
	assertProxyTag(t, event.Tags, "at://did:plc:alice/app.bsky.actor.profile/self", "atproto")
}

func TestProfileEventMapsMastodonProfileWithProxyTag(t *testing.T) {
	profile := source.Profile{
		Identity:    source.ActorIdentity{Provider: "mastodon", ID: "https://social.example/users/alice"},
		DisplayName: "Alice",
		Description: "Hello",
		AvatarURL:   "https://social.example/avatars/alice.png",
		ProfileURL:  "https://social.example/@alice",
	}
	event, err := ProfileEvent(testSeed, profile, replaceableTestTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != nostr.KindProfileMetadata || !event.VerifySignature() {
		t.Fatalf("profile event = %#v", event)
	}
	assertProxyTag(t, event.Tags, "https://social.example/users/alice", "activitypub")
}

func TestFollowEventMapsAllFollowedDIDs(t *testing.T) {
	event, err := FollowEvent(testSeed, blueskyIdentity("did:plc:owner"), identitySet("did:plc:bob", "did:plc:carol"), replaceableTestTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != nostr.KindFollowList || !event.VerifySignature() {
		t.Fatalf("follow event = %#v", event)
	}
	assertPTagsForDIDs(t, event.Tags, "did:plc:bob", "did:plc:carol")
	assertReplaceableTimestamp(t, event)
}

func TestFollowSetEventMapsMetadataAndMembers(t *testing.T) {
	event, err := FollowSetEvent(testSeed, blueskyIdentity("did:plc:owner"), source.List{ID: "at://did:plc:owner/app.bsky.graph.list/friends", Title: "Friends", Description: "People I know", Members: identitySet("did:plc:bob")}, replaceableTestTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != nostr.Kind(30000) || !event.VerifySignature() {
		t.Fatalf("follow set event = %#v", event)
	}
	for key, want := range map[string]string{"d": "at://did:plc:owner/app.bsky.graph.list/friends", "title": "Friends", "description": "People I know"} {
		if tag := event.Tags.Find(key); len(tag) != 2 || tag[1] != want {
			t.Errorf("%s tag = %#v, want %q", key, tag, want)
		}
	}
	assertPTagsForDIDs(t, event.Tags, "did:plc:bob")
	assertReplaceableTimestamp(t, event)
}

func assertReplaceableTimestamp(t *testing.T, event nostr.Event) {
	t.Helper()
	if event.CreatedAt != replaceableTestTimestamp || !event.VerifySignature() {
		t.Fatalf("event timestamp/signature = %d/%v", event.CreatedAt, event.VerifySignature())
	}
}

func TestPostEventRetainsTimestampURLAndKnownReplyParent(t *testing.T) {
	parentKey, err := DeriveKey(testSeed, "did:plc:parent")
	if err != nil {
		t.Fatal(err)
	}
	parent := nostr.Event{ID: nostr.ID{1}, PubKey: parentKey.Public()}
	createdAt := time.Unix(1_700_000_000, 0)
	event, err := PostEvent(testSeed, source.Post{ID: "at://did:plc:alice/app.bsky.feed.post/3k", Author: blueskyIdentity("did:plc:alice"), SourceURL: "https://bsky.app/profile/did:plc:alice/post/3k", Text: "A reply", CreatedAt: createdAt, ReplyToID: "at://did:plc:parent/app.bsky.feed.post/1"}, map[string]nostr.Event{"at://did:plc:parent/app.bsky.feed.post/1": parent})
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != nostr.KindTextNote || event.CreatedAt != nostr.Timestamp(createdAt.Unix()) || !event.VerifySignature() {
		t.Fatalf("post event = %#v", event)
	}
	if event.Content != "A reply" || event.Tags.FindWithValue("r", "https://bsky.app/profile/did:plc:alice/post/3k") == nil {
		t.Fatalf("post content/tags = %q %#v", event.Content, event.Tags)
	}
	assertProxyTag(t, event.Tags, "at://did:plc:alice/app.bsky.feed.post/3k", "atproto")
	if event.Tags.FindWithValue("e", parent.ID.Hex()) == nil || event.Tags.FindWithValue("p", parent.PubKey.Hex()) == nil {
		t.Fatalf("reply tags = %#v", event.Tags)
	}
}

func TestPostEventAddsBlueskyImagesToContentAndIMetaTags(t *testing.T) {
	post := source.Post{
		ID:        "at://did:plc:alice/app.bsky.feed.post/3k",
		Author:    blueskyIdentity("did:plc:alice"),
		SourceURL: "https://bsky.app/profile/did:plc:alice/post/3k",
		Text:      "Two images",
		CreatedAt: time.Unix(1, 0),
		Attachments: []source.Attachment{
			{URL: "https://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/first@jpeg", MIMEType: "image/jpeg", Description: "First image", Width: 1280, Height: 720},
			{URL: "https://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/second@png", MIMEType: "image/png", Description: "Second image"},
		},
	}
	event, err := PostEvent(testSeed, post, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantContent := "Two images\n\nhttps://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/first@jpeg\nhttps://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/second@png"
	if event.Content != wantContent {
		t.Fatalf("content = %q, want %q", event.Content, wantContent)
	}
	wantTags := []nostr.Tag{
		{"imeta", "url https://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/first@jpeg", "m image/jpeg", "alt First image", "dim 1280x720"},
		{"imeta", "url https://cdn.bsky.app/img/feed_fullsize/plain/did:plc:alice/second@png", "m image/png", "alt Second image"},
	}
	for _, want := range wantTags {
		found := false
		for _, tag := range event.Tags {
			if len(tag) == len(want) && strings.Join(tag, "\x00") == strings.Join(want, "\x00") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("imeta tag %#v missing from %#v", want, event.Tags)
		}
	}
}

func TestPostEventPreservesAndAppendsBlueskyLinks(t *testing.T) {
	post := source.Post{
		ID:        "at://did:plc:alice/app.bsky.feed.post/3k",
		Author:    blueskyIdentity("did:plc:alice"),
		SourceURL: "https://bsky.app/profile/did:plc:alice/post/3k",
		Text:      "Already https://same.example here",
		CreatedAt: time.Unix(1, 0),
		Links: []source.Link{
			{URL: "https://same.example"},
			{URL: "https://missing.example"},
			{URL: "https://missing.example"},
			{URL: "https://bsky.app/profile/did:plc:alice/post/3k"},
		},
	}
	event, err := PostEvent(testSeed, post, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantContent := "Already https://same.example here\n\nhttps://missing.example\nhttps://bsky.app/profile/did:plc:alice/post/3k"
	if event.Content != wantContent {
		t.Fatalf("content = %q, want %q", event.Content, wantContent)
	}
	wantRTags := []string{
		"https://bsky.app/profile/did:plc:alice/post/3k",
		"https://same.example",
		"https://missing.example",
	}
	var gotRTags []string
	for _, tag := range event.Tags {
		if len(tag) == 2 && tag[0] == "r" {
			gotRTags = append(gotRTags, tag[1])
		}
	}
	if strings.Join(gotRTags, "\n") != strings.Join(wantRTags, "\n") {
		t.Fatalf("r tags = %#v, want %#v", gotRTags, wantRTags)
	}
}

func TestPostEventAppendsLinksWithoutLeadingBlankLineForEmptyText(t *testing.T) {
	post := source.Post{
		ID:        "at://did:plc:alice/app.bsky.feed.post/3k",
		Author:    blueskyIdentity("did:plc:alice"),
		SourceURL: "https://bsky.app/profile/did:plc:alice/post/3k",
		CreatedAt: time.Unix(1, 0),
		Links:     []source.Link{{URL: "https://one.example"}, {URL: "https://two.example"}},
	}
	event, err := PostEvent(testSeed, post, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://one.example\nhttps://two.example"; event.Content != want {
		t.Fatalf("content = %q, want %q", event.Content, want)
	}
}

func TestPostEventAddsContentWarningAndMastodonMediaMetadata(t *testing.T) {
	post := source.Post{
		ID: "mastodon:https://social.example/users/alice/statuses/42", Author: source.ActorIdentity{Provider: "mastodon", ID: "https://social.example/users/alice"},
		SourceURL: "https://social.example/@alice/42", Text: "Spoiler\n\nBody", ContentWarning: "Spoiler", CreatedAt: time.Unix(1, 0),
		Attachments: []source.Attachment{{URL: "https://cdn.example/movie.mp4", MIMEType: "video/mp4", Description: "Alt", Blurhash: "U8ABC", Width: 1920, Height: 1080}},
	}
	event, err := PostEvent(testSeed, post, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tag := event.Tags.Find("content-warning"); len(tag) != 2 || tag[1] != "Spoiler" {
		t.Fatalf("content-warning tag = %#v", tag)
	}
	assertProxyTag(t, event.Tags, "https://social.example/users/alice/statuses/42", "activitypub")
	if event.Tags.FindWithValue("r", "https://social.example/@alice/42") == nil {
		t.Fatalf("r tag missing from %#v", event.Tags)
	}
	want := nostr.Tag{"imeta", "url https://cdn.example/movie.mp4", "m video/mp4", "alt Alt", "blurhash U8ABC", "dim 1920x1080"}
	if got := event.Tags.Find("imeta"); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("imeta = %#v, want %#v", got, want)
	}
}

func TestPostEventOmitsReplyTagsWhenParentIsUnknown(t *testing.T) {
	event, err := PostEvent(testSeed, source.Post{ID: "at://did:plc:alice/app.bsky.feed.post/3k", Author: blueskyIdentity("did:plc:alice"), SourceURL: "https://bsky.app/profile/did:plc:alice/post/3k", CreatedAt: time.Unix(1, 0), ReplyToID: "at://did:plc:missing/app.bsky.feed.post/1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if event.Tags.Has("e") || event.Tags.Has("p") {
		t.Fatalf("unknown reply parent produced reply tags: %#v", event.Tags)
	}
}

func blueskyIdentity(did string) source.ActorIdentity {
	return source.ActorIdentity{Provider: "bluesky", ID: did}
}

func identitySet(dids ...string) source.IdentitySet {
	set := make(source.IdentitySet, len(dids))
	for _, did := range dids {
		set[blueskyIdentity(did)] = struct{}{}
	}
	return set
}

func assertProxyTag(t *testing.T, tags nostr.Tags, wantID, wantProtocol string) {
	t.Helper()
	tag := tags.Find("proxy")
	if len(tag) != 3 || tag[1] != wantID || tag[2] != wantProtocol {
		t.Fatalf("proxy tag = %#v, want [proxy %q %q]", tag, wantID, wantProtocol)
	}
}

func assertPTagsForDIDs(t *testing.T, tags nostr.Tags, dids ...string) {
	t.Helper()
	for _, did := range dids {
		key, err := DeriveKey(testSeed, did)
		if err != nil {
			t.Fatal(err)
		}
		if tags.FindWithValue("p", key.Public().Hex()) == nil {
			t.Errorf("p tag for %s missing from %#v", did, tags)
		}
	}
}
