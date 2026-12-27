package main

import (
	"log"
	"testing"

	"github.com/mmcdole/gofeed/v2"
	"gotest.tools/v3/assert"
)

func TestConvert(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		url string
	}{
		{url: "https://menthas.com/all/rss"},
		{url: "https://zenn.dev/feed"},
	} {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			feed, err := gofeed.ParseURL(t.Context(), tt.url)
			if err != nil {
				log.Println("err", err)
			}

			f := Convert(feed)
			log.Println(len(f.Items))
		})
	}
}

func TestConvertWithNil(t *testing.T) {
	t.Parallel()

	t.Run("nil feed", func(t *testing.T) {
		t.Parallel()

		converted := Convert(nil)
		assert.Assert(t, converted != nil)
		assert.Equal(t, 0, len(converted.Items))
	})
}
