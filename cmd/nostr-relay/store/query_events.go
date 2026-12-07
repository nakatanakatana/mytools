package store

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"slices"

	"fiatjaf.com/nostr"
	"github.com/moznion/go-sqletch"
	"github.com/moznion/go-sqletch/runtime"
	storesqletch "github.com/nakatanakatana/mytools/cmd/nostr-relay/store/sqletch"
)

type eventQueryMode int

const (
	eventQueryEmpty eventQueryMode = iota
	eventQueryDirect
	eventQueryDeferred
	eventQuerySingleTag
	eventQueryMultiTag
)

type preparedEventQuery struct {
	mode            eventQueryMode
	eventsParams    storesqletch.QueryEventsParams
	idsParams       storesqletch.QueryEventIDsParams
	singleTagParams storesqletch.QueryEventsBySingleTagParams
	byTagParams     storesqletch.QueryEventsByTagParams
}

func (s *SQLiteStore) QueryEvents(ctx context.Context, filter nostr.Filter) (iter.Seq[nostr.Event], error) {
	prepared, err := prepareEventQuery(filter)
	if err != nil {
		return nil, err
	}
	if prepared.mode == eventQueryEmpty {
		return func(func(nostr.Event) bool) {}, nil
	}

	var encodedEvents []string
	switch prepared.mode {
	case eventQuerySingleTag:
		rows, err := s.eventQueries.QueryEventsBySingleTag(ctx, prepared.singleTagParams)
		if err != nil {
			return nil, err
		}
		encodedEvents = make([]string, len(rows))
		for i, row := range rows {
			encodedEvents[i] = row.EventJSON
		}
	case eventQueryMultiTag:
		rows, err := s.eventQueries.QueryEventsByTag(ctx, prepared.byTagParams)
		if err != nil {
			return nil, err
		}
		encodedEvents = make([]string, len(rows))
		for i, row := range rows {
			encodedEvents[i] = row.EventJSON
		}
	case eventQueryDeferred:
		idRows, err := s.eventQueries.QueryEventIDs(ctx, prepared.idsParams)
		if err != nil {
			return nil, err
		}
		if len(idRows) == 0 {
			return func(func(nostr.Event) bool) {}, nil
		}
		ids := make([]string, len(idRows))
		for i, row := range idRows {
			ids[i] = row.ID
		}
		encodedIDs, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		encodedEvents, err = s.readQueries.EventsByIDs(ctx, string(encodedIDs))
		if err != nil {
			return nil, err
		}
	case eventQueryDirect:
		rows, err := s.eventQueries.QueryEvents(ctx, prepared.eventsParams)
		if err != nil {
			return nil, err
		}
		encodedEvents = make([]string, len(rows))
		for i, row := range rows {
			encodedEvents[i] = row.EventJSON
		}
	}

	events := make([]nostr.Event, 0, len(encodedEvents))
	for _, encoded := range encodedEvents {
		var event nostr.Event
		if err := json.Unmarshal([]byte(encoded), &event); err != nil {
			return nil, fmt.Errorf("decode stored event: %w", err)
		}
		events = append(events, event)
	}

	return func(yield func(nostr.Event) bool) {
		for _, event := range events {
			if !yield(event) {
				return
			}
		}
	}, nil
}

func (s *SQLiteStore) explainEventQuery(ctx context.Context, filter nostr.Filter) (string, error) {
	prepared, err := prepareEventQuery(filter)
	if err != nil {
		return "", err
	}
	switch prepared.mode {
	case eventQueryEmpty:
		return "", nil
	case eventQuerySingleTag:
		plan, err := s.eventQueries.ExplainQueryEventsBySingleTag(ctx, prepared.singleTagParams, runtime.ExplainOptions{})
		if err != nil {
			return "", err
		}
		return plan.Output, nil
	case eventQueryMultiTag:
		plan, err := s.eventQueries.ExplainQueryEventsByTag(ctx, prepared.byTagParams, runtime.ExplainOptions{})
		if err != nil {
			return "", err
		}
		return plan.Output, nil
	case eventQueryDeferred:
		plan, err := s.eventQueries.ExplainQueryEventIDs(ctx, prepared.idsParams, runtime.ExplainOptions{})
		if err != nil {
			return "", err
		}
		return plan.Output, nil
	default:
		plan, err := s.eventQueries.ExplainQueryEvents(ctx, prepared.eventsParams, runtime.ExplainOptions{})
		if err != nil {
			return "", err
		}
		return plan.Output, nil
	}
}

func prepareEventQuery(filter nostr.Filter) (preparedEventQuery, error) {
	if filter.LimitZero ||
		(filter.IDs != nil && len(filter.IDs) == 0) ||
		(filter.Authors != nil && len(filter.Authors) == 0) ||
		(filter.Kinds != nil && len(filter.Kinds) == 0) ||
		(filter.Since != 0 && filter.Until != 0 && filter.Since > filter.Until) {
		return preparedEventQuery{mode: eventQueryEmpty}, nil
	}

	tagNames := slices.Sorted(maps.Keys(filter.Tags))
	for _, tagName := range tagNames {
		if len(filter.Tags[tagName]) == 0 {
			return preparedEventQuery{mode: eventQueryEmpty}, nil
		}
	}

	var author sqletch.Omittable[string]
	var authorsJSON sqletch.Omittable[string]
	switch len(filter.Authors) {
	case 1:
		author = sqletch.Present(filter.Authors[0].Hex())
	default:
		if len(filter.Authors) > 1 {
			encoded, err := json.Marshal(filter.Authors)
			if err != nil {
				return preparedEventQuery{}, err
			}
			authorsJSON = sqletch.Present(string(encoded))
		}
	}

	var kind sqletch.Omittable[int64]
	var kindsJSON sqletch.Omittable[string]
	switch len(filter.Kinds) {
	case 1:
		kind = sqletch.Present(int64(filter.Kinds[0]))
	default:
		if len(filter.Kinds) > 1 {
			encoded, err := json.Marshal(filter.Kinds)
			if err != nil {
				return preparedEventQuery{}, err
			}
			kindsJSON = sqletch.Present(string(encoded))
		}
	}

	var since sqletch.Omittable[int64]
	if filter.Since != 0 {
		since = sqletch.Present(int64(filter.Since))
	}

	var until sqletch.Omittable[int64]
	if filter.Until != 0 {
		until = sqletch.Present(int64(filter.Until))
	}

	resultLimit := int64(-1)
	if filter.Limit > 0 {
		resultLimit = int64(filter.Limit)
	}

	if len(filter.IDs) == 0 && len(tagNames) > 0 {
		firstTag := tagNames[0]
		firstTagValues := filter.Tags[firstTag]
		if len(firstTagValues) == 1 {
			extraTags, err := buildExtraTagTree(tagNames[1:], filter.Tags, storesqletch.QueryEventsBySingleTagTagMatch)
			if err != nil {
				return preparedEventQuery{}, err
			}
			return preparedEventQuery{
				mode: eventQuerySingleTag,
				singleTagParams: storesqletch.QueryEventsBySingleTagParams{
					TagName:     firstTag,
					TagValue:    firstTagValues[0],
					Author:      author,
					AuthorsJSON: authorsJSON,
					Kind:        kind,
					KindsJSON:   kindsJSON,
					Since:       since,
					Until:       until,
					ResultLimit: resultLimit,
					ExtraTags:   extraTags,
				},
			}, nil
		}

		firstValues, err := json.Marshal(firstTagValues)
		if err != nil {
			return preparedEventQuery{}, err
		}
		extraTags, err := buildExtraTagTree(tagNames[1:], filter.Tags, storesqletch.QueryEventsByTagTagMatch)
		if err != nil {
			return preparedEventQuery{}, err
		}
		return preparedEventQuery{
			mode: eventQueryMultiTag,
			byTagParams: storesqletch.QueryEventsByTagParams{
				TagName:       firstTag,
				TagValuesJSON: string(firstValues),
				Author:        author,
				AuthorsJSON:   authorsJSON,
				Kind:          kind,
				KindsJSON:     kindsJSON,
				Since:         since,
				Until:         until,
				ResultLimit:   resultLimit,
				ExtraTags:     extraTags,
			},
		}, nil
	}

	// When there are no IDs or tags and a LIMIT is present, queries that require
	// sorting across multiple index ranges (multiple authors/kinds, or author
	// without kind) benefit from a covering-index ID scan followed by PK fetch.
	if len(filter.IDs) == 0 && resultLimit > 0 && needsDeferredIDScan(len(filter.Authors), len(filter.Kinds)) {
		return preparedEventQuery{
			mode: eventQueryDeferred,
			idsParams: storesqletch.QueryEventIDsParams{
				Author:      author,
				AuthorsJSON: authorsJSON,
				Kind:        kind,
				KindsJSON:   kindsJSON,
				Since:       since,
				Until:       until,
				ResultLimit: resultLimit,
			},
		}, nil
	}

	var id sqletch.Omittable[string]
	var idsJSON sqletch.Omittable[string]
	switch len(filter.IDs) {
	case 1:
		id = sqletch.Present(filter.IDs[0].Hex())
	default:
		if len(filter.IDs) > 1 {
			encoded, err := json.Marshal(filter.IDs)
			if err != nil {
				return preparedEventQuery{}, err
			}
			idsJSON = sqletch.Present(string(encoded))
		}
	}

	extraTags, err := buildExtraTagTree(tagNames, filter.Tags, storesqletch.QueryEventsTagMatch)
	if err != nil {
		return preparedEventQuery{}, err
	}

	return preparedEventQuery{
		mode: eventQueryDirect,
		eventsParams: storesqletch.QueryEventsParams{
			ID:          id,
			IdsJSON:     idsJSON,
			Author:      author,
			AuthorsJSON: authorsJSON,
			Kind:        kind,
			KindsJSON:   kindsJSON,
			Since:       since,
			Until:       until,
			ResultLimit: resultLimit,
			ExtraTags:   extraTags,
		},
	}, nil
}

func needsDeferredIDScan(authorCount, kindCount int) bool {
	if authorCount == 0 && kindCount <= 1 {
		return false
	}
	if authorCount == 1 && kindCount == 1 {
		return false
	}
	return true
}

func buildExtraTagTree(tagNames []string, tags nostr.TagMap, leafFn func(string, string) runtime.Tree) (runtime.Tree, error) {
	if len(tagNames) == 0 {
		return runtime.Tree{}, nil
	}
	leaves := make([]runtime.Tree, 0, len(tagNames))
	for _, tagName := range tagNames {
		encoded, err := json.Marshal(tags[tagName])
		if err != nil {
			return runtime.Tree{}, err
		}
		leaves = append(leaves, leafFn(tagName, string(encoded)))
	}
	if len(leaves) == 1 {
		return leaves[0], nil
	}
	return storesqletch.And(leaves...), nil
}
