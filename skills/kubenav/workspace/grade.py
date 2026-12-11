#!/usr/bin/env python3
"""按断言给 kubenav 技能评测的 answer.md 打分。"""
import json, os, re, sys

WS = os.path.expanduser('~/.config/opencode/kubenav-workspace/iteration-1')

def text(path):
    try:
        return open(path, encoding='utf-8').read()
    except FileNotFoundError:
        return ''

def has(t, *pats):
    return all(re.search(p, t, re.I | re.S) for p in pats)

def any_of(t, *pats):
    return any(re.search(p, t, re.I | re.S) for p in pats)

CHECKS = {
    0: [
        ("session-scope", lambda t: any_of(t, r'kubenav\s+-e\b', r'use\s+--env')),
        ("only-current-shell", lambda t: has(t, r'KUBECONFIG') and any_of(t, r'当前 shell', r'当前会话', r'当前终端', r'本会话')),
        ("global-untouched", lambda t: any_of(t, r'(不|不会|无需|不要).{0,12}(改|碰|动|影响|修改).{0,40}(全局|默认|~\.kube/config)', r'全局默认.{0,12}(不变|不受影响|不动|没被)')),
        ("verify-current", lambda t: has(t, r'kubenav\s+current')),
        ("plugin-need", lambda t: any_of(t, r'插件', r'wrapper', r'包装函数')),
        ("unset-fallback", lambda t: any_of(t, r'unset\s+KUBECONFIG', r'回到全局')),
        ("avoid-global-switch", lambda t: any_of(t, r'不要.{0,10}kubenav\s+use', r'勿用.{0,10}use', r'别用.{0,10}use', r'不要.{0,10}裸\s*kubenav', r'不带.{0,8}-e.{0,12}(全局|影响)', r'要避开')),
    ],
    1: [
        ("probe-availability", lambda t: any_of(t, r'(服务|API ?Server|apiserver).{0,12}(可用|是否可用|可用性)', r'/version')),
        ("status-meanings", lambda t: any_of(t, r'available', r'服务可用', r'可用') and any_of(t, r'authentication failed', r'TLS error', r'timeout', r'认证失败', r'TLS ?错误', r'超时')),
        ("identity-informational", lambda t: has(t, r'identity') or any_of(t, r'身份')),
        ("unsupported-not-failure", lambda t: any_of(t, r'接口不可用.{0,20}(不|非).{0,10}(失败|故障)', r'(不是|不算|并非).{0,4}失败', r'(不是|不算|并非).{0,4}故障', r'仍算成功', r'退出\s*0', r'属(正常|于正常))')),
        ("401-is-failure", lambda t: any_of(t, r'401', r'认证失败')),
        ("exit-code", lambda t: any_of(t, r'退出码', r'exit.{0,6}code')),
    ],
    2: [
        ("uses-complete", lambda t: has(t, r'__complete')),
        ("id-format", lambda t: any_of(t, r'32.{0,8}(位|hex|十六进制)', r'ID.{0,6}名称', r'名称.{0,6}ID')),
        ("use-by-id", lambda t: has(t, r'use\s+<ID>|kubenav\s+use\s+\$?(ID|id|entry)')),
        ("no-table-parsing", lambda t: any_of(t, r'(不要|别|不能|禁止|不|勿).{0,16}(解析|parse|grep|awk).{0,16}(表格|ls|show|probe|渲染)', r'人读.{0,10}(表格|输出).{0,24}(不稳定|不要解析|不作为|不能当)', r'(ls|表格).{0,20}(不能当数据源|不稳定)')),
        ("exit-codes", lambda t: any_of(t, r'退出码', r'\b0/1/2\b', r'0.{0,4}1.{0,4}2')),
    ],
}

def main():
    out = {}
    for i, checks in CHECKS.items():
        for cfg in ("with_skill", "without_skill"):
            base = os.path.join(WS, f'eval-{i}', cfg, 'outputs')
            t = text(os.path.join(base, 'answer.md'))
            # 有的运行把答案写成脚本而没写 answer.md，一并计入。
            for extra in ('kubenav-ids.sh', 'script.sh'):
                t += '\n' + text(os.path.join(base, extra))
            results = [{"text": name, "passed": bool(fn(t)), "evidence": ""} for name, fn in checks]
            passed = sum(r["passed"] for r in results)
            out[f'eval-{i}-{cfg}'] = {"expectations": results, "passed": passed, "total": len(results)}
            print(f'eval-{i} {cfg}: {passed}/{len(results)}')
            for r in results:
                if not r["passed"]:
                    print('   MISS', r["text"])
    json.dump(out, open(os.path.join(WS, 'grade-summary.json'), 'w'), ensure_ascii=False, indent=2)

if __name__ == '__main__':
    main()
