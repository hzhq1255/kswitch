package activation

import (
	"context"
	"errors"
	"sort"
	"time"

	"k8s.io/client-go/tools/clientcmd"

	"github.com/hzhq1255/kubenav/internal/kube"
	"github.com/hzhq1255/kubenav/internal/library"
	"github.com/hzhq1255/kubenav/internal/managed"
)

// Namespace 提供当前生效受管条目的命名空间候选和切换。
// Candidates 只在生效配置属于受管条目时给出候选；Switch 只改当前 context 的
// 命名空间，条目的名称、ID 和元信息保持不变。
type Namespace interface {
	Candidates(env string, timeout time.Duration) (NamespaceCandidates, error)
	CandidatesContext(ctx context.Context, env string, timeout time.Duration) (NamespaceCandidates, error)
	LocalCandidates(env string) (NamespaceCandidates, error)
	Switch(env, namespace string) (NamespaceChange, error)
}

// NamespaceCandidates 是命名空间候选及其来源。Online 为 true 时 Names 恰好是
// 集群返回的列表；为 false 时 Names 是离线回退集合，Reason 说明回退原因。
type NamespaceCandidates struct {
	Names   []string
	Current string // 生效配置的当前命名空间；在线结果未读取时为空。
	Online  bool
	Reason  string // 离线回退原因，使用 kube 状态分类；在线或无法尝试时为空。
}

// NamespaceChange 是切换后实际生效的受管条目和命名空间。
type NamespaceChange struct {
	Name, ID, Namespace string
}

// namespaceListUnavailable 用于 ListError 之外的未知回退原因，避免把原始响
// 应或凭据带到调用方。
const namespaceListUnavailable = "namespace list unavailable"

// managedEntryChangedMessage 是库内条目校验失败时的统一拒绝原因；与 Switch 的
// 外部修改检查共用同一文案，终端层已有对应翻译。
const managedEntryChangedMessage = "managed entry changed outside kubenav; retry the namespace switch"

// Candidates 使用 context.Background() 委托 CandidatesContext，保持原有调用方
// 不必传 context。
func (w activation) Candidates(env string, timeout time.Duration) (NamespaceCandidates, error) {
	return w.CandidatesContext(context.Background(), env, timeout)
}

// CandidatesContext 返回可切换的命名空间。生效配置属于受管条目且集群列表成功
// 时，Names 就是服务端列表（排序去重），不并入库内名称、当前命名空间或
// "default"；读取失败、认证失败或配置依赖外部认证程序时回退到当前命名空间、
// "default" 和库内各条目配置中的命名空间，并通过 Reason 给出 kube 状态分类。
// ctx 取消或超时时立即返回 ctx.Err()，不用离线候选掩盖调用方的取消；timeout
// 继续限制列表请求本身（与 ctx 截止时间取较早者）。
// 生效配置不是受管条目时立即返回与 Switch 相同的拒绝错误，不生成无法提交的候选。
func (w activation) CandidatesContext(ctx context.Context, env string, timeout time.Duration) (NamespaceCandidates, error) {
	active, err := w.activeManaged(env)
	if err != nil {
		return NamespaceCandidates{}, err
	}
	names, listErr := kube.ListNamespaces(ctx, active.Config, timeout)
	if listErr == nil {
		return NamespaceCandidates{Names: normalized(names), Online: true}, nil
	}
	// 列表失败可能来自调用方取消或截止时间；这类控制流直接返回，避免回退掩盖。
	if err := ctx.Err(); err != nil {
		return NamespaceCandidates{}, err
	}
	offline, err := w.offlineCandidates(active.Details.Namespace)
	if err != nil {
		return NamespaceCandidates{}, err
	}
	return NamespaceCandidates{Names: offline, Current: active.Details.Namespace, Reason: listReason(listErr)}, nil
}

// LocalCandidates 只汇总本地受管库中的命名空间候选，不访问集群。Names 是当前
// 命名空间、"default" 和库内各条目配置中的命名空间（排序去重），Current 是同一
// 次读取得到的生效命名空间；Online 恒为 false 且 Reason 为空。生效配置不是受管
// 条目时立即返回与 Switch 相同的拒绝错误，与 Candidates 的读取和解码错误一致。
func (w activation) LocalCandidates(env string) (NamespaceCandidates, error) {
	active, err := w.activeManaged(env)
	if err != nil {
		return NamespaceCandidates{}, err
	}
	names, err := w.offlineCandidates(active.Details.Namespace)
	if err != nil {
		return NamespaceCandidates{}, err
	}
	return NamespaceCandidates{Names: names, Current: active.Details.Namespace}, nil
}

// activeManaged 读取生效配置并确认它属于受管条目；Candidates 与 LocalCandidates
// 共用这段读取和解码，避免本地候选与在线候选对拒绝条件产生分歧。
// 生效来源确实是库内条目但校验失败（例如 YAML 被外部修改后摘要不再匹配）时，
// 返回与 Switch 相同的拒绝原因，避免误报为库外配置。
func (w activation) activeManaged(env string) (kube.Active, error) {
	active, entry, err := w.ReadActive(env)
	if err != nil {
		return kube.Active{}, err
	}
	if entry != nil {
		return active, nil
	}
	if w.managedEntryChanged(active) {
		return kube.Active{}, errors.New(managedEntryChangedMessage)
	}
	return kube.Active{}, errors.New("current kubeconfig is not a managed entry; switch to a managed entry first")
}

// managedEntryChanged 重新确认生效来源是否是库内条目、但条目校验失败。
// ReadActive 在校验失败时只把受管条目标记为 nil，这里按来源路径和目录记录
// 复原失败原因：来源不属于库内路径时返回 false，保持真正的库外配置语义。
func (w activation) managedEntryChanged(active kube.Active) bool {
	if len(active.Origins) == 0 {
		return false
	}
	id := w.managedOrigin(active.Origins[0])
	if id == "" {
		return false
	}
	for _, origin := range active.Origins[1:] {
		if w.managedOrigin(origin) != id {
			return false
		}
	}
	changed := false
	err := w.store.InTransaction(func(tx library.Transaction) error {
		entry, err := managed.Find(tx, id)
		if err != nil {
			return nil
		}
		_, err = managed.Inspect(tx, entry)
		changed = err != nil
		return nil
	})
	return err == nil && changed
}

// offlineCandidates 汇总当前命名空间、"default" 和库内条目配置中的命名空间。
func (w activation) offlineCandidates(current string) ([]string, error) {
	offline := map[string]struct{}{"default": {}}
	if current != "" {
		offline[current] = struct{}{}
	}
	err := w.store.InTransaction(func(tx library.Transaction) error {
		entries, err := tx.List()
		if err != nil {
			return err
		}
		for _, entry := range entries {
			data, err := tx.Read(entry)
			if err != nil {
				// 损坏条目由目录视图报告，候选列表只跳过它。
				continue
			}
			_, details, err := kube.ParseManaged(data, entry.Context)
			if err != nil {
				continue
			}
			offline[details.Namespace] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sortedSet(offline), nil
}

// listReason 把列表失败映射为固定的 kube 状态分类；未知分类统一使用通用原因。
func listReason(err error) string {
	var listErr kube.ListError
	if !errors.As(err, &listErr) {
		return namespaceListUnavailable
	}
	switch listErr.Status {
	case kube.Authentication, kube.Forbidden, kube.TLSError, kube.Network, kube.Timeout,
		kube.Invalid, kube.ExternalAuth, kube.UnexpectedNamespaceStatus, kube.InvalidNamespaceList:
		return listErr.Status
	}
	return namespaceListUnavailable
}

// Switch 将当前生效受管条目的当前 context 切换到 namespace，并持久化新的 YAML 和摘要。
// 生效配置不是受管条目、命名空间不合法或条目在读取后被外部修改时拒绝写入。
// 命名空间不影响版本和身份探测，因此保留历史探测结果，不清空 Probe。
func (w activation) Switch(env, namespace string) (change NamespaceChange, err error) {
	if err := kube.ValidateNamespace(namespace); err != nil {
		return change, err
	}
	err = w.defaultLock(func() error {
		active, entry, err := w.readActive(env)
		if err != nil {
			return err
		}
		if entry == nil {
			// 库内条目校验失败（如摘要不匹配）与真正的库外配置区分开。
			if w.managedEntryChanged(active) {
				return errors.New(managedEntryChangedMessage)
			}
			return errors.New("current kubeconfig is not a managed entry; switch to a managed entry first")
		}
		return w.store.InTransaction(func(tx library.Transaction) error {
			fresh, err := managed.Find(tx, entry.ID)
			if err != nil {
				return err
			}
			// 目录记录在读取后发生变化时拒绝覆盖，避免改掉其他进程刚写入的配置。
			if fresh.Digest != entry.Digest {
				return errors.New(managedEntryChangedMessage)
			}
			data, err := tx.Read(fresh)
			if err != nil {
				return err
			}
			config, details, err := kube.ParseManaged(data, fresh.Context)
			if err != nil {
				return err
			}
			if details.Namespace == namespace {
				change = NamespaceChange{Name: fresh.Name, ID: fresh.ID, Namespace: namespace}
				return nil
			}
			config.Contexts[details.Context].Namespace = namespace
			updated, err := clientcmd.Write(*config)
			if err != nil || len(updated) > kube.MaxConfigBytes {
				return errors.New("cannot serialize managed kubeconfig")
			}
			probe := fresh.Probe
			fresh.ReplaceConfig(library.Digest(updated))
			fresh.Probe = probe
			if err := tx.Apply([]library.Change{{Entry: fresh, Data: updated}}); err != nil {
				return err
			}
			change = NamespaceChange{Name: fresh.Name, ID: fresh.ID, Namespace: namespace}
			return nil
		})
	})
	return change, err
}

// normalized 排序并去重集群返回的名称。
func normalized(names []string) []string {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return sortedSet(set)
}

func sortedSet(set map[string]struct{}) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
