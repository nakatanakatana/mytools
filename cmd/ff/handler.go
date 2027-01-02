package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/mmcdole/gofeed/v2"
)

var (
	ErrMustSetURL        = errors.New("must set URL")
	ErrCannotSetMultiURL = errors.New("cannot set multiple URL")
)

func parseAndValidateURL(r *http.Request) (string, error) {
	queries := r.URL.Query()

	upstream, ok := queries["url"]
	if !ok {
		return "", ErrMustSetURL
	}

	if len(upstream) != 1 {
		return "", ErrCannotSetMultiURL
	}

	return upstream[0], nil
}

func createHandler(filtersMap FilterFuncMap, modifiersMap ModifierFuncMap) http.HandlerFunc {
	return createHandlerWithClient(filtersMap, modifiersMap, newSafeHTTPClient(requestTimeout))
}

func createHandlerWithClient(
	filtersMap FilterFuncMap, modifiersMap ModifierFuncMap, client *http.Client,
) http.HandlerFunc {
	if client == nil {
		client = newSafeHTTPClient(requestTimeout)
	}
	parser := gofeed.NewParser()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)

			return
		}

		u, err := parseAndValidateURL(r)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, err)

			return
		}

		if _, err := validateURLScheme(u); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintln(w, fmt.Errorf("ParseURL Error: %w", err))

			return
		}

		upstreamReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil) // #nosec G704
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintln(w, fmt.Errorf("ParseURL Error: %w", err))

			return
		}

		resp, err := client.Do(upstreamReq) // #nosec G704
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintln(w, fmt.Errorf("ParseURL Error: %w", err))

			return
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		resp.Body = io.NopCloser(io.LimitReader(resp.Body, maxCacheBodyBytes))
		originFeed, err := parser.ParseResponse(resp)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintln(w, fmt.Errorf("ParseURL Error: %w", err))

			return
		}

		filters, modifiers := parseQueries(r.URL.Query(), filtersMap, modifiersMap)

		filteredFeed, err := Apply(r.Context(), originFeed, filters, modifiers)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintln(w, err)

			return
		}

		c := Convert(filteredFeed)

		rss, err := c.ToRss()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintln(w, err)

			return
		}

		w.WriteHeader(http.StatusOK)

		if r.Method == http.MethodHead {
			return
		}

		_, _ = fmt.Fprintln(w, rss) // #nosec G705
	}
}
