// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"container/list"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// Time zones of viewers (the tz parameter of series reads, which anonymous
// visitors of public boards send) and of the instance. Only canonical IANA
// names load: time.LoadLocation also accepts spellings such as
// "America/./New_York" or, on a case-insensitive file system, "asia/tokyo",
// and returns a Location named after the spelling, so every variant would
// be a new zone. Loaded zones are kept in a small LRU cache.

const (
	// zoneCacheMax bounds the zone cache (instance zone and viewer zones).
	zoneCacheMax = 64
	// maxZoneName bounds a zone name; the longest IANA name has 32 bytes.
	maxZoneName = 64
	// zoneListingTTL is how long a zoneinfo directory listing is reused
	// before a name it lacks makes it read again (tzdata updates).
	zoneListingTTL = 10 * time.Minute
	// maxZoneListings bounds the cached directory listings.
	maxZoneListings = 256
)

// zoneCache is an LRU cache of loaded zones by canonical name.
type zoneCache struct {
	mu  sync.Mutex
	max int
	ll  *list.List // *zoneEntry, most recently used first
	m   map[string]*list.Element
}

type zoneEntry struct {
	name string
	loc  *time.Location
}

func newZoneCache(max int) *zoneCache {
	return &zoneCache{max: max, ll: list.New(), m: map[string]*list.Element{}}
}

func (c *zoneCache) get(name string) (*time.Location, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[name]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(e)
	return e.Value.(*zoneEntry).loc, true
}

func (c *zoneCache) add(name string, loc *time.Location) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[name]; ok {
		c.ll.MoveToFront(e)
		return
	}
	c.m[name] = c.ll.PushFront(&zoneEntry{name: name, loc: loc})
	for c.ll.Len() > c.max {
		last := c.ll.Back()
		c.ll.Remove(last)
		delete(c.m, last.Value.(*zoneEntry).name)
	}
}

func (c *zoneCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

// zones caches loaded time zones by canonical IANA name.
var zones = newZoneCache(zoneCacheMax)

// loadZone loads an IANA time zone, cached. Only canonical names load
// (canonicalZoneName, zoneNameExact). "Local" is refused: the host's zone
// is never an instance or viewer setting.
func loadZone(name string) (*time.Location, error) {
	if loc, ok := zones.get(name); ok {
		return loc, nil
	}
	if name == "Local" || !canonicalZoneName(name) || !zoneNameExact(name) {
		return nil, errUnknownZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	zones.add(name, loc)
	return loc, nil
}

// canonicalZoneName reports whether name has the shape of an IANA zone
// name: at most maxZoneName bytes of segments made of ASCII letters,
// digits, "_", "+" and "-", separated by single slashes (no empty, "." or
// ".." segment, no leading or trailing slash).
func canonicalZoneName(name string) bool {
	if name == "" || len(name) > maxZoneName {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" {
			return false
		}
		for i := 0; i < len(seg); i++ {
			switch b := seg[i]; {
			case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9', b == '_', b == '+', b == '-':
			default:
				return false
			}
		}
	}
	return true
}

// zoneNameExact reports whether name is spelled as on disk in the first
// zoneinfo directory that resolves it: on a case-insensitive file system
// "asia/tokyo" opens Asia/Tokyo, which time.LoadLocation then calls
// "asia/tokyo". A name that no directory resolves is left to
// time.LoadLocation, whose other sources (zip archives, the embedded
// tzdata) match names exactly.
func zoneNameExact(name string) bool {
	for _, dir := range zoneDirs() {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			continue
		}
		p := dir
		for _, seg := range strings.Split(name, "/") {
			if !zoneListings.has(p, seg) {
				return false
			}
			p = filepath.Join(p, seg)
		}
		return true
	}
	return true
}

var (
	zoneDirsOnce sync.Once
	zoneDirList  []string
)

// zoneDirs returns the directories time.LoadLocation reads, in its order:
// $ZONEINFO when it names a directory, then the zoneinfo directories of
// Unix systems. Directories that do not exist are left out.
func zoneDirs() []string {
	zoneDirsOnce.Do(func() {
		var cands []string
		if z := os.Getenv("ZONEINFO"); z != "" {
			cands = append(cands, z)
		}
		cands = append(cands, "/usr/share/zoneinfo", "/usr/share/lib/zoneinfo", "/usr/lib/locale/TZ", "/etc/zoneinfo")
		for _, d := range cands {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				zoneDirList = append(zoneDirList, d)
			}
		}
	})
	return zoneDirList
}

// listingCache keeps the entry names of zoneinfo directories. Only the
// roots of zoneDirs and directories reached through exactly matching
// entries are listed, so the cache holds real zoneinfo directories only.
type listingCache struct {
	mu sync.Mutex
	m  map[string]listing
}

type listing struct {
	names map[string]struct{}
	at    time.Time
}

var zoneListings = &listingCache{m: map[string]listing{}}

// has reports whether directory dir has an entry spelled exactly name.
func (c *listingCache) has(dir, name string) bool {
	c.mu.Lock()
	l, ok := c.m[dir]
	c.mu.Unlock()
	if ok {
		if _, found := l.names[name]; found || time.Since(l.at) < zoneListingTTL {
			return found
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	l = listing{names: make(map[string]struct{}, len(entries)), at: time.Now()}
	for _, e := range entries {
		l.names[e.Name()] = struct{}{}
	}
	c.mu.Lock()
	if _, cached := c.m[dir]; cached || len(c.m) < maxZoneListings {
		c.m[dir] = l
	}
	c.mu.Unlock()
	_, found := l.names[name]
	return found
}

// instanceZone returns the instance time zone; an unknown name falls back
// as in DeviceService (JST for the default name, else UTC) and is logged.
func instanceZone(s config.Snapshot, log *slog.Logger) *time.Location {
	name := s.String(config.KeyInstanceTimezone)
	loc, err := loadZone(name)
	if err == nil {
		return loc
	}
	if log != nil {
		log.Warn("unknown instance time zone; using a fixed offset", "zone", name, "err", err)
	}
	if name == "Asia/Tokyo" {
		return time.FixedZone("JST", 9*3600)
	}
	return time.UTC
}

type zoneError struct{}

func (zoneError) Error() string { return "core: unknown time zone" }

var errUnknownZone error = zoneError{}
