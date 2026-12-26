package main

import "testing"

func TestHC12YingcePublicBaseURL(t *testing.T) {
	got := withYingcePublicBaseURL([]string{"A=1"}, "http://127.0.0.1:18790/")
	if len(got) != 2 || got[1] != "CANVAS_PUBLIC_BASE_URL=http://127.0.0.1:18790" {
		t.Fatalf("未配置时应补 core-engine 回环地址：%v", got)
	}
	kept := withYingcePublicBaseURL([]string{"CANVAS_PUBLIC_BASE_URL=https://canvas.example.com"}, "http://127.0.0.1:18790")
	if len(kept) != 1 || kept[0] != "CANVAS_PUBLIC_BASE_URL=https://canvas.example.com" {
		t.Fatalf("站长已配置时不覆盖：%v", kept)
	}
	blank := withYingcePublicBaseURL([]string{"CANVAS_PUBLIC_BASE_URL= "}, "http://127.0.0.1:1")
	if blank[len(blank)-1] != "CANVAS_PUBLIC_BASE_URL=http://127.0.0.1:1" {
		t.Fatalf("空值按未配置处理：%v", blank)
	}
}
