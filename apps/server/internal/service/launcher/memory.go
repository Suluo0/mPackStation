package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 自动内存分配的常量。
//
// 标定基准是真实实例：mods/ 下 189 个 jar（游戏内展开成 253 个 mod，差额来自
// jar-in-jar 内嵌模组与 loader 自带模块），实测 java 常驻工作集 8.77 GB。
// 其中堆内约 6 GB，其余是元空间 / 直接内存 / JIT 代码缓存等堆外开销 ——
// 所以 -Xmx 不需要等于工作集，但要覆盖堆内需求并留出余量。
// 公式 base + 35 MB/jar = 8.5 GB，正好落在这个位置上。校准过程见记录文档 G-014。
const (
	// baseMemoryMB 是原版 + 加载器 + JVM 自身的固定开销。
	baseMemoryMB = 2048
	// perModMemoryMB 是每个 jar 的经验增量（对应堆内约 32 MB + 余量）。
	perModMemoryMB = 35
	// floorMemoryMB 是任何情况下都不该低于的堆下限。
	floorMemoryMB = 2048
	// systemReserveMB 是留给操作系统与其他进程的余量。
	systemReserveMB = 4096
	// alignMB 是推荐值的对齐粒度：堆按 512 MB 台阶给，避免出现 8663 这种碎值。
	alignMB = 512
	// unknownTotalMB 是读不到物理内存时的保守假设值。
	unknownTotalMB = 8192
	// defaultXmsMB 是初始堆。选了「Xms 给小值」策略：启动快，空闲时不白占内存。
	defaultXmsMB = 1024
)

// MemoryPlan 是一次启动的完整内存方案，也是前端展示与任务日志的记录单元。
type MemoryPlan struct {
	TotalMB       uint64   `json:"total_mb"`
	AvailableMB   uint64   `json:"available_mb"`
	ModCount      int      `json:"mod_count"`
	NeedMB        uint64   `json:"need_mb"`
	CeilingMB     uint64   `json:"ceiling_mb"`
	MinMB         uint64   `json:"min_mb"`
	RecommendedMB uint64   `json:"recommended_mb"`
	MaxMB         uint64   `json:"max_mb"`
	XmsMB         uint64   `json:"xms_mb"`
	JvmArgs       []string `json:"jvm_args"`
	Notes         []string `json:"notes"`
}

// CountMods 数实例 mods/ 下的 .jar 数量。
//
// 目录不存在时返回 0 而不是报错：整合包「装好版本但还没铺模组」的阶段确实没有
// mods/，这不是异常。
func CountMods(minecraftDir string) int {
	entries, err := os.ReadDir(filepath.Join(minecraftDir, "mods"))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".jar") {
			n++
		}
	}
	return n
}

// PlanFor 探测本机内存 + 数该实例的模组，产出一份方案。
func PlanFor(minecraftDir string) MemoryPlan {
	total, avail, _ := systemMemoryMB()
	return RecommendMemory(total, avail, CountMods(minecraftDir))
}

// PlanForVersion follows the kernel's instance layout for mrpack installs.
func PlanForVersion(minecraftDir, version string) MemoryPlan {
	if version == "" || version == "." || version == ".." || strings.ContainsAny(version, `/\:`) {
		return PlanFor(minecraftDir)
	}
	isolated := filepath.Join(minecraftDir, "versions", version)
	hasContent := func(dir string) bool {
		for _, name := range []string{"mods", "config", "defaultconfigs", "saves"} {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.IsDir() {
				return true
			}
		}
		return false
	}
	marker, err := os.Stat(filepath.Join(isolated, ".mpack-isolated-profile"))
	if (err == nil && marker.Mode().IsRegular()) || (hasContent(isolated) && !hasContent(minecraftDir)) {
		return PlanFor(isolated)
	}
	return PlanFor(minecraftDir)
}

// RecommendMemory 按「物理内存 + 模组数」给出一个堆区间。
//
// 四个值的关系恒定是 floor ≤ min ≤ recommended ≤ max ≤ ceiling，且都对齐到 512 MB。
// min/max 是留给用户手动微调的余地：低于 min 会明显紧张，高于 max 只是浪费内存。
func RecommendMemory(totalMB, availMB uint64, modCount int) MemoryPlan {
	plan := MemoryPlan{
		TotalMB:     totalMB,
		AvailableMB: availMB,
		ModCount:    modCount,
		JvmArgs:     GameJVMArgs(),
		Notes:       []string{},
	}

	effectiveTotal := totalMB
	if effectiveTotal == 0 {
		// 读不到物理内存（非 Windows/Linux，或系统 API 失败）：不猜一个很激进的值，
		// 按 8 GB 机器保守估算，并把这件事写进 notes 让用户自己确认。
		effectiveTotal = unknownTotalMB
		plan.Notes = append(plan.Notes, "未能读取物理内存，按 8 GB 机器保守估算")
	}

	plan.NeedMB = uint64(baseMemoryMB) + uint64(modCount)*perModMemoryMB
	plan.CeilingMB = memoryCeiling(effectiveTotal)

	min := clampMB(plan.NeedMB*85/100, floorMemoryMB, plan.CeilingMB)
	rec := clampMB(plan.NeedMB, floorMemoryMB, plan.CeilingMB)
	max := clampMB(plan.NeedMB*125/100, floorMemoryMB, plan.CeilingMB)

	// 先对齐再夹一次 ceiling：对齐是向上取整，可能越过上限。
	plan.MinMB = minU64(alignUp(min), plan.CeilingMB)
	plan.RecommendedMB = minU64(alignUp(rec), plan.CeilingMB)
	plan.MaxMB = minU64(alignUp(max), plan.CeilingMB)
	plan.XmsMB = minU64(defaultXmsMB, plan.RecommendedMB)

	if modCount == 0 {
		plan.Notes = append(plan.Notes,
			"未在 mods/ 下找到 .jar，按原版 + 加载器的开销估算")
	}
	if plan.NeedMB > plan.CeilingMB {
		plan.Notes = append(plan.Notes, fmt.Sprintf(
			"物理内存 %.1f GB，%d 个模组按经验需要 %.1f GB，已收敛到硬件上限 %.1f GB；低于需求可能表现为卡顿或换页",
			float64(effectiveTotal)/1024, modCount,
			float64(plan.NeedMB)/1024, float64(plan.CeilingMB)/1024))
	}
	if availMB > 0 && plan.RecommendedMB > availMB {
		plan.Notes = append(plan.Notes, fmt.Sprintf(
			"当前可用内存只有 %.1f GB，低于推荐值；建议先关掉其他程序再启动",
			float64(availMB)/1024))
	}
	return plan
}

// memoryCeiling 是堆的硬件上限：取「物理内存六成」与「物理内存减 4 GB」中较小者。
//
// 为什么要减 4 GB：堆是 JVM 独占的，物理内存还要养操作系统、显卡驱动、浏览器等。
// 31.5 GB 机器给出 18.9 GB，8 GB 机器收敛到 4 GB。
func memoryCeiling(totalMB uint64) uint64 {
	if totalMB == 0 {
		return floorMemoryMB
	}
	ceiling := totalMB * 6 / 10
	if totalMB > systemReserveMB {
		if soft := totalMB - systemReserveMB; soft < ceiling {
			ceiling = soft
		}
	}
	if ceiling < floorMemoryMB {
		ceiling = floorMemoryMB
	}
	return ceiling
}

// GameJVMArgs 返回 MC 客户端用的 G1 调优参数（Aikar's flags 中等档）。
//
// 来源：Aikar（PaperMC 核心维护者）2017 年发布的参数集，官方页 https://mcflags.emc.gs，
// PaperMC 官方文档收录，Prism Launcher / MultiMC / HMCL / PCL2 等主流启动器内置。
// 它调的对象就是 G1 本身 —— CMS 在 JDK 14 已移除，1.21.1 需要的 Java 21 只剩
// G1 / ZGC / Shenandoah，ZGC 对客户端吞吐不经济，所以调好的 G1 仍是首选。
//
// 相对原版剔除两项（各有代价，而收益在我们的场景里不成立）：
//
//	-XX:+AlwaysPreTouch      只在 Xms == Xmx 时才有意义；本产品 Xms 给小值，
//	                         预触碰的只是初始那一小段堆，白白拖慢启动。
//	-XX:+DisableExplicitGC   模组里有些原生绑定靠 System.gc() 回收直接内存，
//	                         禁掉之后堆外可能越吃越多，风险不对称。
func GameJVMArgs() []string {
	return []string{
		"-XX:+UseG1GC",
		"-XX:+ParallelRefProcEnabled",
		"-XX:MaxGCPauseMillis=200",
		"-XX:+UnlockExperimentalVMOptions",
		"-XX:G1NewSizePercent=30",
		"-XX:G1MaxNewSizePercent=40",
		"-XX:G1HeapRegionSize=8M",
		"-XX:G1ReservePercent=20",
		"-XX:G1HeapWastePercent=5",
		"-XX:G1MixedGCCountTarget=4",
		"-XX:InitiatingHeapOccupancyPercent=15",
		"-XX:G1MixedGCLiveThresholdPercent=90",
		"-XX:G1RSetUpdatingPauseTimePercent=5",
		"-XX:SurvivorRatio=32",
		"-XX:MaxTenuringThreshold=1",
		"-XX:+PerfDisableSharedMem",
		"-Dusing.aikars.flags=https://mcflags.emc.gs",
		"-Daikars.new.flags=true",
	}
}

// JoinJVMArgs 把参数列表拼成 mpack-launcher 的 --jvm-args 值。
//
// 内核那边是 clap 的 `value_delimiter = ' '`，所以要拼成一个空格分隔的字符串，
// 而任何一个参数里出现空格都会被拆错 —— JVM 参数不会含空格，这里也不必转义。
func JoinJVMArgs(args []string) string {
	return strings.Join(args, " ")
}

func clampMB(v, lo, hi uint64) uint64 {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func alignUp(v uint64) uint64 {
	return (v + alignMB - 1) / alignMB * alignMB
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}
