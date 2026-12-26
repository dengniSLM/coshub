package store

import (
	"reflect"
	"testing"
)

func TestSamplePreviewMediaIDs(t *testing.T) {
	cover := int64(103)
	// 10 张有序媒体，首帧必须置顶 cover=103，并从其余 9 张中等距抽取 4 张共 5 张不重复帧
	ordered := []int64{101, 102, 103, 104, 105, 106, 107, 108, 109, 110}
	sampled := SamplePreviewMediaIDs(&cover, ordered, 5)
	if len(sampled) != 5 {
		t.Fatalf("期望抽样 5 帧，实际=%v", sampled)
	}
	if sampled[0] != 103 {
		t.Fatalf("首帧必须为封面 ID 103，实际=%v", sampled)
	}
	seen := make(map[int64]bool)
	for _, id := range sampled {
		if seen[id] {
			t.Fatalf("抽样预览帧存在重复 ID: %v", sampled)
		}
		seen[id] = true
	}

	// 仅 2 张图时返回全部 2 张
	short := SamplePreviewMediaIDs(nil, []int64{21, 22}, 5)
	if !reflect.DeepEqual(short, []int64{21, 22}) {
		t.Fatalf("短序列抽样不符: %v", short)
	}
}

func TestExtractHotThemesFromTitles(t *testing.T) {
	titles := []string{
		"蕾姆 花嫁 特别篇",
		"蕾姆 女仆 下午茶",
		"蕾姆 兔女郎 福利合集",
		"圣洁修女 忏悔室",
		"暗黑修女 私房自拍",
		"2B 机械纪元 原片",
		"2B 花嫁 白丝",
		"NO.015 舰长福利 合集",
	}
	// 假设 "花嫁" 已存在于手工自定义标签中，应自动从 AutoThemes 去重排除
	exclude := map[string]struct{}{
		"花嫁": {},
	}

	chips := ExtractHotThemesFromTitles(titles, exclude, 20)
	if len(chips) == 0 {
		t.Fatalf("应提取出高频角色与服饰主题词")
	}

	chipMap := make(map[string]int)
	for _, c := range chips {
		chipMap[c.Name] = c.AlbumCount
	}

	if _, exists := chipMap["花嫁"]; exists {
		t.Fatalf("已在手工标签中的 '花嫁' 不应在自动主题词中重复出现")
	}
	if chipMap["蕾姆"] != 3 {
		t.Fatalf("高频角色词 '蕾姆' 应命中 3 套，实际=%d (all=%+v)", chipMap["蕾姆"], chips)
	}
	if chipMap["修女"] != 2 {
		t.Fatalf("服饰词典 '修女' 应命中 2 套，实际=%d", chipMap["修女"])
	}
	if chipMap["2B"] != 2 {
		t.Fatalf("高频角色词 '2B' 应命中 2 套，实际=%d", chipMap["2B"])
	}
	if _, stopExists := chipMap["合集"]; stopExists {
		t.Fatalf("停用词 '合集' 不应出现在自动主题词中")
	}
}
