// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
)

// pagedServer answers GET /v1/vpcs with one VPC per page, `pages` pages in all,
// and records each request's query. failPage, when positive, answers that page
// with a 500.
func pagedServer(t *testing.T, pages, failPage int) (*cloudafrica.Client, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		page := len(queries)
		if page == failPage {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		next := ""
		if page < pages {
			next = fmt.Sprintf(`,"nextCursor":"c%d"`, page)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[{"id":"vpc-%d"}]%s}`, page, next)
	}))
	t.Cleanup(srv.Close)
	c, err := cloudafrica.New(srv.URL, cloudafrica.StaticToken("cak_x"))
	if err != nil {
		t.Fatal(err)
	}
	return c, &queries
}

func TestListVPCsReadsEveryPage(t *testing.T) {
	c, queries := pagedServer(t, 3, 0)
	got, err := listVPCs(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, v := range got {
		ids = append(ids, *v.Id)
	}
	if want := []string{"vpc-1", "vpc-2", "vpc-3"}; !slices.Equal(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
	if want := []string{"limit=200", "cursor=c1&limit=200", "cursor=c2&limit=200"}; !slices.Equal(*queries, want) {
		t.Errorf("queries = %v, want %v", *queries, want)
	}
}

func TestListVPCsReturnsNoPartialList(t *testing.T) {
	c, _ := pagedServer(t, 3, 2)
	got, err := listVPCs(context.Background(), c)
	if err == nil || got != nil {
		t.Errorf("got %v, err %v; want an error and no list", got, err)
	}
}

func TestAllPagesRefusesARepeatedCursor(t *testing.T) {
	calls := 0
	got, err := allPages(func(*string, int) (*[]int, *string, error) {
		calls++
		if calls > 2 {
			t.Fatal("kept reading after the cursor repeated")
		}
		next := "c1"
		return &[]int{calls}, &next, nil
	})
	if err == nil || got != nil {
		t.Errorf("got %v, err %v; want an error and no list", got, err)
	}
}
