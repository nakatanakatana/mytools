package main

import (
	"github.com/gorilla/feeds"
	"github.com/mmcdole/gofeed/v2"
)

func convertItem(i *gofeed.Item) *feeds.Item {
	if i == nil {
		return nil
	}

	item := &feeds.Item{
		Title:       i.Title,
		Link:        &feeds.Link{Href: i.Link},
		Description: i.Description,
		Id:          i.ID,
		Content:     i.Content,
	}

	if len(i.Authors) > 0 {
		item.Author = &feeds.Author{Name: i.Authors[0].Name, Email: i.Authors[0].Email}
	}

	if !i.Updated.IsZero() {
		item.Updated = i.Updated
	}

	if !i.Published.IsZero() {
		item.Created = i.Published
	}

	return item
}

func Convert(f *gofeed.Feed) *feeds.Feed {
	if f == nil {
		return &feeds.Feed{}
	}

	feed := &feeds.Feed{
		Title:       f.Title,
		Link:        &feeds.Link{Href: f.Link},
		Description: f.Description,
		Copyright:   f.Copyright,
	}

	if len(f.Authors) > 0 {
		feed.Author = &feeds.Author{Name: f.Authors[0].Name, Email: f.Authors[0].Email}
	}

	if !f.Updated.IsZero() {
		feed.Updated = f.Updated
	}

	if !f.Published.IsZero() {
		feed.Created = f.Published
	}

	if f.Image != (gofeed.Image{}) {
		feed.Image = &feeds.Image{Url: f.Image.URL, Title: f.Image.Title}
	}

	items := make([]*feeds.Item, 0, len(f.Items))

	for idx := range f.Items {
		if item := convertItem(&f.Items[idx]); item != nil {
			items = append(items, item)
		}
	}

	feed.Items = items

	return feed
}
