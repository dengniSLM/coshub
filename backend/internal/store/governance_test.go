package store

import "testing"

func TestParseDeclaredSpecCounts(t *testing.T) {
	cases := []struct {
		spec    string
		wantImg int
		wantVid int
		hasImg  bool
		hasVid  bool
	}{
		{"52P 638MB", 52, 0, true, false},
		{"31P+6V 511MB", 31, 6, true, true},
		{"101P1V-5.54G", 101, 1, true, true},
		{"1106P7V 12GB", 1106, 7, true, true},
		{"9V", 0, 9, false, true},
		{"45图 2视频", 45, 2, true, true},
		{"", 0, 0, false, false},
	}

	for _, tc := range cases {
		img, vid, hi, hv := ParseDeclaredSpecCounts(tc.spec)
		if img != tc.wantImg || vid != tc.wantVid || hi != tc.hasImg || hv != tc.hasVid {
			t.Fatalf("ParseDeclaredSpecCounts(%q) = (%d,%d,%v,%v), want (%d,%d,%v,%v)",
				tc.spec, img, vid, hi, hv, tc.wantImg, tc.wantVid, tc.hasImg, tc.hasVid)
		}
	}
}

func TestClusterDuplicateAlbums(t *testing.T) {
	input := []DuplicateAlbumCandidate{
		{ID: 1, CoserID: 10, CoserName: "兔娘", IssueCode: "NO.005", ThemeTitle: "修女", ImageCount: 50, TotalSizeBytes: 500_000_000},
		{ID: 2, CoserID: 10, CoserName: "兔娘", IssueCode: "NO.005", ThemeTitle: "圣洁修女合集版", ImageCount: 48, TotalSizeBytes: 420_000_000},
		// NO.000 泛期号不应被误判为同期重复
		{ID: 3, CoserID: 10, CoserName: "兔娘", IssueCode: "NO.000", ThemeTitle: "散图A", ImageCount: 20, TotalSizeBytes: 100_000_000},
		{ID: 4, CoserID: 10, CoserName: "兔娘", IssueCode: "NO.000", ThemeTitle: "散图B", ImageCount: 25, TotalSizeBytes: 120_000_000},
	}

	groups := clusterDuplicateAlbums(input, 20)
	if len(groups) != 1 || len(groups[0].Albums) != 2 {
		t.Fatalf("期望仅 NO.005 聚为 1 组重复, got=%+v", groups)
	}
}
