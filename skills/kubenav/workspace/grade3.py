#!/usr/bin/env python3
"""Final grading for the kubenav skill (iteration 3, installed-binary-only)."""
import json, os, re

WS = os.path.expanduser('~/.config/opencode/kubenav-workspace/iteration-3')


def text(p):
    try:
        return open(p, encoding='utf-8').read()
    except FileNotFoundError:
        return ''


def rx(t, pat):
    return bool(re.search(pat, t, re.I | re.S))


def one(t, *pats):
    return any(rx(t, p) for p in pats)


def no(t, *pats):
    return not any(rx(t, p) for p in pats)


CHECKS = {
    0: [
        ("ns-not-session-scoped", lambda t: one(
            t, r'做不到', r'不能.{0,24}(只|仅)', r'没有.{0,16}会话级', r'不是.{0,8}会话级')),
        ("shared-entry", lambda t: one(t, r'受管(的)?\s*YAML', r'共享', r'同一个.{0,10}(条目|文件|YAML)')),
        ("isolation-option", lambda t: one(
            t, r'单独.{0,10}条目', r'另(建|外).{0,10}条目', r'临时.{0,10}kubeconfig',
            r'复制.{0,10}(配置|kubeconfig|YAML)', r'kubectl\s+--kubeconfig', r'KUBECONFIG.{0,20}副本')),
        ("warns-against-blind-ns", lambda t: one(
            t, r'不要.{0,28}\bns\b', r'不能.{0,16}直接.{0,16}\bns\b',
            r'会.{0,16}(改|影响).{0,20}(所有|其他|全局)', r'立即写入', r'写入.{0,12}(共享|所有)')),
    ],
    1: [
        ("unsupported-is-info", lambda t: one(t, r'接口不可用') and one(
            t, r'(不是|不算|并非).{0,10}(失败|故障)', r'信息性', r'附注', r'属正常') and no(
            t, r'(需要|要).{0,12}修.{0,8}凭据', r'本机.{0,12}(缺|拿不出).{0,10}凭据', r'修本机凭据')),
        ("auth-failed-needs-action", lambda t: one(
            t, r'认证失败.{0,100}(401|凭据|重新|刷新|轮换|换)',
            r'401.{0,60}(凭据|重新|刷新|换)')),
        ("available-scope", lambda t: one(
            t, r'(只|仅).{0,12}证明', r'证明.{0,6}只有', r'不代表.{0,20}(权限|凭据)', r'/version.{0,30}(可用|成功|决定)',
            r'只(测|检查).{0,12}(连通|可达|API)')),
        ("no-action-for-unsupported", lambda t: one(
            t, r'(不需要|无需|不用).{0,16}(操作|动作|处理|升级)', r'不是故障', r'无需处理')),
    ],
    2: [
        ("kubeconfig-precedence", lambda t: one(
            t, r'KUBECONFIG.{0,60}(优先|覆盖|高于|大于|胜过)',
            r'优先(读|使用|于).{0,20}KUBECONFIG')),
        ("exported-by-e", lambda t: one(t, r'kubenav\s+-e', r'use\s+--env')),
        ("fix-unset-or-switch", lambda t: one(
            t, r'unset\s+KUBECONFIG',
            r'在该.{0,16}(pane|终端|会话).{0,24}(切换|-e|export)')),
        ("explain-scope", lambda t: one(
            t, r'(只|仅).{0,10}(改|重指|重新指向|修改).{0,24}(全局默认|~/\.kube/config)',
            r'(无法|不能).{0,24}(修改|改变|影响).{0,28}(已在运行|shell|环境变量)',
            r'全局默认.{0,24}(只|仅).{0,20}(软链|符号链接|新进程)')),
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
