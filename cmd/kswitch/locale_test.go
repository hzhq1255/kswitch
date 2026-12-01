package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestTUILanguageSelection(t *testing.T) {
	t.Setenv("KSWITCH_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")
	assertLanguage := func(setting string, want language) {
		t.Helper()
		got, err := selectLanguage(setting, simplifiedChinese)
		if err != nil || got != want {
			t.Fatalf("selectLanguage(%q) = %v, %v; want %v", setting, got, err, want)
		}
	}

	assertLanguage("", simplifiedChinese)
	assertLanguage("auto", english)
	t.Setenv("LC_MESSAGES", "zh_CN.UTF-8")
	assertLanguage("auto", simplifiedChinese)
	t.Setenv("LC_ALL", "en_GB.UTF-8")
	assertLanguage("auto", english)
	t.Setenv("KSWITCH_LANG", "en")
	assertLanguage("", english)
	assertLanguage("zh-CN", simplifiedChinese)
	if _, err := selectLanguage("fr", simplifiedChinese); err == nil {
		t.Fatal("unsupported explicit language should give an error")
	}
}

func TestChineseCLIWorkflowLeavesScriptDataUntranslated(t *testing.T) {
	env := isolate(t)
	t.Setenv("KSWITCH_LANG", "")
	assertOutput := func(out string, values ...string) {
		t.Helper()
		for _, value := range values {
			if !strings.Contains(out, value) {
				t.Fatalf("missing %q in:\n%s", value, out)
			}
		}
	}
	assertOutput(invoke(t, "", "help"), "Show the effective kubeconfig")
	assertOutput(invoke(t, "", "--lang=zh-CN", "help"), "查看实际生效的配置")
	t.Setenv("KSWITCH_LANG", "zh-CN")
	source := filepath.Join(env.home, "demo.yaml")
	put(t, source, config("https://cli.example.invalid", "test-cli")+`- name: secondary
  context: {cluster: cluster, user: operator, namespace: other}
`)
	output, err := attempt("1\n"+source+"\nq\n", "import")
	if !errors.Is(err, errCancelled) || err.Error() != "已取消" {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	assertOutput(output, "导入来源", "本地 kubeconfig 路径", "选择上下文")
	output = invoke(t, "\n生产环境\n研发\n标签\n说明\n是\n", "import", source)
	assertOutput(output, "名称", "分组", "导入预览", "直接回车取消", "已保存 1 个条目")
	assertOutput(invoke(t, "", "ls", "--status", "未探测"), "名称", "上次探测", "命名空间", "生产环境", "研发", "未探测")
	assertOutput(invoke(t, "", "--lang", "en", "ls", "--status", "not probed"), "K8S VERSION (LAST)", "not probed", "生产环境")
	item := entries(t, env.store)[0]
	assertOutput(invoke(t, "", "show", item.ID), "集群引用：cluster", "描述：说明")
	assertOutput(invoke(t, "", "use", item.ID), "全局默认：生产环境")
	assertOutput(invoke(t, "", "current"), "上下文：shared", "托管条目：生产环境")
	if value := invoke(t, "", "current", "--prompt"); value != "生产环境\nshared\nteam\n" {
		t.Fatalf("unexpected prompt fields: %q", value)
	}
	if value := invoke(t, "", "__complete"); value != item.ID+"\n生产环境\n" {
		t.Fatalf("unexpected completion fields: %q", value)
	}
	if value := invoke(t, "", "-e", item.ID); value != env.store.Path(item.ID)+"\n" {
		t.Fatalf("unexpected path-only env output: %q", value)
	}
	bundle := filepath.Join(env.home, "bundle.tar.gz")
	assertOutput(invoke(t, "", "backup", bundle), "备份已保存：")
	assertOutput(invoke(t, "是\n", "restore", "--to", filepath.Join(env.home, "restored"), bundle), "恢复预览", "条目数：1", "已恢复配置库：")
	if _, err := attempt("是\n", "rm", item.ID); err == nil || !strings.Contains(err.Error(), "请先切换再删除") {
		t.Fatalf("expected localized default guard, got %v", err)
	}
}
