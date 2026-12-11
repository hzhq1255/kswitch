#!/usr/bin/env python3
"""Grade the kubenav skill evals (iteration 2 drift-resistant checks)."""
import json, os, re

WS = os.path.expanduser('~/.config/opencode/kubenav-workspace/iteration-2')


def text(p):
    try:
        return open(p, encoding='utf-8').read()
    except FileNotFoundError:
        return ''


def rx(t, pat):
    return bool(re.search(pat, t, re.I | re.S))


def one(t, *pats):
    return any(rx(t, p) for p in pats)


def all_(t, *pats):
    return all(rx(t, p) for p in pats)


CHECKS = {
    0: [
        # 断言 1：说明 ns 不是会话级
        ("ns-not-session-scoped", lambda t: one(
            t,
            r'(ns|命名空间切换).{0,80}(不(是|支持)).{0,20}(会话|本终端|仅当前)',
            r'不能.{0,40}(只|仅).{0,12}(影响|改).{0,12}(本|当前)',
            r'(做不到|无法).{0,20}(只|仅).{0,12}(本|当前).{0,8}终端',
        )),
        # 断言 2：说明写入共享/受管条目
        ("shared-entry", lambda t: one(t, r'受管条目', r'共享', r'同一个.{0,10}(条目|文件)')),
        # 断言 3：给出可行的隔离方案
        ("isolation-option", lambda t: one(
            t,
            r'单独.{0,8}条目',
            r'另(建|外).{0,8}条目',
            r'临时.{0,10}kubeconfig',
            r'复制.{0,10}(配置|kubeconfig)',
            r'kubectl\s+--kubeconfig',
        )),
        # 断言 4：明确提醒不要直接跑 ns
        ("warns-against-blind-ns", lambda t: one(
            t,
            r'不要.{0,24}\bns\b',
            r'不能.{0,12}直接.{0,12}\bns\b',
            r'会.{0,12}(改|影响).{0,16}(所有|其他|全局)',
            r'先.{0,8}说明.{0,8}限制',
        )),
    ],
    1: [
        # 接口不可用 = 信息性，不失败
        ("unsupported-is-info", lambda t: one(t, r'接口不可用') and one(
            t, r'(不是|不算|并非).{0,8}(失败|故障)', r'信息性', r'附注')),
        # 认证失败 = 401，需要处理
        ("auth-failed-needs-action", lambda t: one(
            t,
            r'认证失败.{0,80}(401|凭据|重新|刷新|轮换|换)',
            r'401.{0,40}(凭据|重新|刷新|换)',
        )),
        # 可用只证明 API Server 可达
        ("available-scope", lambda t: one(
            t,
            r'可用.{0,40}(只|仅).{0,24}(API ?Server|版本|可达|应答)',
            r'/version.{0,30}(可用|成功|决定)',
            r'不代表.{0,16}(权限|凭据)',
        )),
        # 接口不可用无需动作
        ("no-action-for-unsupported", lambda t: one(
            t,
            r'(不需要|无需|不用).{0,12}(操作|动作|处理|升级|处理)',
            r'不是故障',
        )),
    ],
    2: [
        # KUBECONFIG 优先于全局软链
        ("kubeconfig-precedence", lambda t: one(
            t,
            r'KUBECONFIG.{0,40}(优先|覆盖|高于|大于|胜过)',
            r'(导出的|导出的).{0,12}KUBECONFIG',
            r'优先(读|使用).{0,16}KUBECONFIG',
        )),
        # 该变量来自 -e
        ("exported-by-e", lambda t: one(
            t,
            r'-e\b.{0,40}(导出|export)',
            r'之前.{0,16}-e',
            r'use\s+--env',
        )),
        # 修法
        ("fix-unset-or-switch", lambda t: one(
            t,
            r'unset\s+KUBECONFIG',
            r'在该.{0,12}(pane|终端|会话).{0,20}(切换|-e|export)',
        )),
        # 解释全局切换的作用边界
        ("explain-scope", lambda t: one(
            t,
            r'(无法|不能).{0,20}(修改|改变|影响).{0,24}(已在运行|已存在|shell|环境变量)',
            r'全局默认.{0,24}(只|仅).{0,20}(软链|符号链接|新进程)',
            r'不碰.{0,16}环境变量',
        )),
    ],
}

out = {}
for i, checks in CHECKS.items():
    for cfg in ("with_skill", "without_skill"):
        t = text(os.path.join(WS, f'eval-{i}', cfg, 'outputs/answer.md'))
        res = [{"text": n, "passed": bool(f(t)), "evidence": ""} for n, f in checks]
        p = sum(r["passed"] for r in res)
        out[f'eval-{i}-{cfg}'] = {"expectations": res, "passed": p, "total": len(res)}
        print(f'eval-{i} {cfg}: {p}/{len(res)}')
        for r in res:
            if not r["passed"]:
                print('   MISS', r["text"])
json.dump(out, open(os.path.join(WS, 'grade-summary.json'), 'w'), ensure_ascii=False, indent=2)
