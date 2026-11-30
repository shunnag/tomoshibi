// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package qsform

import (
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		raw  string
		key  string
		want Pair
	}{
		{"devKey=AA:BB:CC:DD:EE:01&level=1", "devKey", Pair{"devKey", "AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:01"}},
		{"devKey=ab+c%d", "devKey", Pair{"devKey", "ab+c%d", "ab+c%d"}},
		{"devKey=AA%3ABB", "devKey", Pair{"devKey", "AA%3ABB", "AA:BB"}},
		{"%75serKey=ab+%2b%20%253A", "userKey", Pair{"userKey", "ab+%2b%20%253A", "ab++ %3A"}},
		{"readKey=%z%41%%25%", "readKey", Pair{"readKey", "%z%41%%25%", "%zA%%%"}},
		{"a+b=A%26B%3dc=d;e", "a+b", Pair{"a+b", "A%26B%3dc=d;e", "A&B=c=d;e"}},
		{"readKey=&n=1", "readKey", Pair{"readKey", "", ""}},
		{"readKey&readKey=second", "readKey", Pair{"readKey", "", ""}},
		{"_=1764471600000&n=1", "n", Pair{"n", "1", "1"}},
	}
	for _, tt := range tests {
		got, ok := ParseQuery(tt.raw).Get(tt.key)
		if !ok || got != tt.want {
			t.Errorf("ParseQuery(%q).Get(%q) = %+v, %v; want %+v", tt.raw, tt.key, got, ok, tt.want)
		}
	}
}

func TestQueryOrder(t *testing.T) {
	q := ParseQuery("&&n=2&%6e=1&N=3&&=value&")
	want := Query{{"n", "2", "2"}, {"n", "1", "1"}, {"N", "3", "3"}, {"", "value", "value"}}
	if !reflect.DeepEqual(q, want) {
		t.Fatalf("ParseQuery returned %#v, want %#v", q, want)
	}
	if got, ok := q.Get("n"); !ok || got != want[0] {
		t.Errorf("Get(n) = %#v, %v", got, ok)
	}
	if got, ok := q.Get("readKey"); ok || got != (Pair{}) {
		t.Errorf("Get(readKey) = %#v, %v for absent key", got, ok)
	}
}

func TestDecodeTime(t *testing.T) {
	for raw, want := range map[string]string{
		"2026-11-30 12:00:00":         "2026-11-30 12:00:00",
		"2026-11-30%2012:00:00":       "2026-11-30 12:00:00",
		"2026-11-30+12:00:00":         "2026-11-30 12:00:00",
		"2026-11-30T00:00:00+09:00":   "2026-11-30T00:00:00 09:00",
		"2026-11-30T00:00:00%2B09:00": "2026-11-30T00:00:00+09:00",
		"2026%2f1%2f5+3%3a04%3A05":    "2026/1/5 3:04:05",
		"%2520+%2b%zz":                "%20 +%zz",
		"":                            "",
	} {
		if got := DecodeTime(raw); got != want {
			t.Errorf("DecodeTime(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseForm(t *testing.T) {
	tests := []struct {
		body string
		want Form
	}{
		{"writeKey=k&data%5B0%5D%5Bd1%5D=1.5&data%5B1%5D%5Bd1%5D=2.5",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "1.5"}, {"d1": "2.5"}}, HasData: true}},
		{"data[1][d1]=2&data[0][d1]=1&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "1"}, {"d1": "2"}}, HasData: true}},
		{"data[5][d1]=5&data[][d1]=6&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "5"}, {"d1": "6"}}, HasData: true}},
		{"writeKey=k&d1=1&d2=2",
			Form{Top: map[string]string{"writeKey": "k", "d1": "1", "d2": "2"}}},
		{"data[10][created]=1700000000000&data%5b2%5D[d1]=+28&data[010][time]=1&" +
			"data[2][created]=2026-11-30+12%3A00%3A00%2B09:00&writ%65Key=k%2b",
			Form{Top: map[string]string{"writeKey": "k+"}, HasData: true, Elements: []map[string]string{
				{"d1": " 28", "created": "2026-11-30 12:00:00+09:00"},
				{"created": "1700000000000", "time": "1"},
			}}},
		{"data[][d1]=a&data[18446744073709551616][d1]=big&data[000][d1]=zero&" +
			"data[][d1]=b&data[9999999999999999999][d1]=small",
			Form{Top: map[string]string{}, HasData: true, Elements: []map[string]string{
				{"d1": "zero"}, {"d1": "small"}, {"d1": "big"}, {"d1": "a"}, {"d1": "b"},
			}}},
		{"writeKey=old&data[3][d1]=1&data[03][d1]=&writeKey=new&data[3][cmnt]=a%26b%3dc=x%zz",
			Form{Top: map[string]string{"writeKey": "new"}, HasData: true, Elements: []map[string]string{
				{"d1": "", "cmnt": "a&b=c=x%zz"},
			}}},
		{"data[4][d1][unit]=V&data%5B4%5D%5Bmeta%5D%5Bdevice%5D%5Bid%5D=9&" +
			"data[4][d2]=7&metadata[x]=y",
			Form{Top: map[string]string{"metadata[x]": "y"}, HasData: true, Elements: []map[string]string{
				{"d1[unit]": "V", "meta[device][id]": "9", "d2": "7"},
			}}},
		{"data[d1]=3&data[cmnt]=room+A&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, HasData: true,
				Elements: []map[string]string{{"d1": "3", "cmnt": "room A"}}}},
		{"data[]=ignored&data[3]=also+ignored&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, HasData: true}},
		{"Data[0][d1]=1&datastream[2]=2&d1=&d2&x+y=%2520+",
			Form{Top: map[string]string{"Data[0][d1]": "1", "datastream[2]": "2", "d1": "", "d2": "", "x y": "%20 "}}},
	}
	for _, tt := range tests {
		got, err := ParseForm([]byte(tt.body))
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseForm(%q) = %+v, %v; want %+v", tt.body, got, err, tt.want)
		}
	}
}

func TestParseFormRejectsNonForm(t *testing.T) {
	for _, body := range []string{"", " & ", "writeKey", "data%3Dvalue", `{"cmnt":"x=y"}`, " \t\ufeff [\"x=y\"]"} {
		if _, err := ParseForm([]byte(body)); err == nil {
			t.Errorf("ParseForm(%q) succeeded", body)
		}
	}
}

// Appendix C.7 sends the same bulk points under three different header sets.
func TestParseFormClientBodies(t *testing.T) {
	want := Form{
		Top:      map[string]string{"writeKey": "a1b2c3d4e5f60718"},
		Elements: []map[string]string{{"d1": "1.5"}, {"d1": "2.5"}},
		HasData:  true,
	}
	for _, variant := range []string{"encoded-brackets", "raw-brackets-text-plain", "no-content-type"} {
		t.Run(variant, func(t *testing.T) {
			path := filepath.Join("../../../compat-tests/vectors", "c07-urldataarray-"+variant+".yaml")
			v, err := vector.LoadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			req, err := v.Steps[0].Request.Build()
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseForm(req.Body)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("ParseForm = %#v, %v; want %#v", got, err, want)
			}
		})
	}
}

func TestParseFormBulk(t *testing.T) {
	const count = 3000
	var body strings.Builder
	body.WriteString("writeKey=k")
	for i := count - 1; i >= 0; i-- {
		fmt.Fprintf(&body, "&data[%d][d1]=%d", i, i)
	}
	got, err := ParseForm([]byte(body.String()))
	if err != nil || len(got.Elements) != count {
		t.Fatalf("got %d elements, error %v", len(got.Elements), err)
	}
	for i, point := range got.Elements {
		if point["d1"] != strconv.Itoa(i) {
			t.Fatalf("element %d has d1 = %q", i, point["d1"])
		}
	}
}

func FuzzParseQuery(f *testing.F) {
	for _, seed := range []string{"", "&&", "devKey=A%3aB+%25%", "start=2026-11-30+12:30:00", "a+b=x%26y&flag"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		q := ParseQuery(raw)
		for field := range strings.SplitSeq(raw, "&") {
			if field == "" {
				continue
			}
			name, value, _ := strings.Cut(field, "=")
			if len(q) == 0 || q[0].Raw != value {
				t.Fatalf("lost raw field %q", field)
			}
			if want, err := url.PathUnescape(name); err == nil && q[0].Key != want {
				t.Fatalf("decoded name %q, want %q", q[0].Key, want)
			}
			if want, err := url.PathUnescape(value); err == nil && q[0].Value != want {
				t.Fatalf("decoded value %q, want %q", q[0].Value, want)
			}
			if want, err := url.QueryUnescape(value); err == nil && DecodeTime(value) != want {
				t.Fatalf("DecodeTime(%q) = %q, want %q", value, DecodeTime(value), want)
			}
			q = q[1:]
		}
		if len(q) != 0 {
			t.Fatalf("unexpected trailing pairs %#v", q)
		}
	})
}

func FuzzParseForm(f *testing.F) {
	f.Add("data%5B3%5D%5Bcmnt%5D=x&writeKey=old", "x&=+%")
	f.Add("data[][d1]=&data[99999999999999999999][deep][field]=1", "気温")
	f.Add("%zz=&data[0][", "")
	f.Fuzz(func(t *testing.T, fields, value string) {
		// Put arbitrary fields between two known assignments. The final
		// writeKey and appended point must survive regardless of their contents.
		encoded := url.QueryEscape(value)
		body := "writeKey=&" + fields + "&writeKey=" + encoded + "&data[][cmnt]=" + encoded
		form, err := ParseForm([]byte(body))
		if err != nil || !form.HasData || len(form.Elements) == 0 {
			t.Fatalf("missing appended point, error %v", err)
		}
		if got, ok := form.Top["writeKey"]; !ok || got != value {
			t.Errorf("writeKey = %q, %v, want %q", got, ok, value)
		}
		last := form.Elements[len(form.Elements)-1]
		if got, ok := last["cmnt"]; !ok || got != value || len(last) != 1 {
			t.Errorf("appended point = %#v, want cmnt = %q", last, value)
		}
	})
}
