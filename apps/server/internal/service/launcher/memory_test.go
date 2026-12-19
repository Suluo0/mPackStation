package launcher

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMemoryPlanNoWarningsIsAnArray(t *testing.T) {
	data, err := json.Marshal(RecommendMemory(32293, 6407, 3))
	if err != nil || !strings.Contains(string(data), `"notes":[]`) {
		t.Fatalf("memory plan without warnings must include an empty array: %s (%v)", data, err)
	}
}

// 校准用例：本机 31.5 GB 物理内存 + 189 个 jar（游戏内展开成 253 个 mod）。
// 实测常驻工作集 8.77 GB，公式给出 8.5 GB —— 只要这条断言还在，
// 说明 perModMemoryMB 的标定没有被无意改掉。
func TestRecommendMemory_CalibratedAgainstRealInstance(t *testing.T) {
	plan := RecommendMemory(32256, 20000, 189)

	if plan.NeedMB != 8663 {
		t.Fatalf("need = %d, want 8663 (2048 + 189*35)", plan.NeedMB)
	}
	if plan.RecommendedMB != 8704 {
		t.Fatalf("recommended = %d, want 8704 (8663 对齐到 512 台阶)", plan.RecommendedMB)
	}
	if plan.CeilingMB != 19353 {
		t.Fatalf("ceiling = %d, want 19353 (32256 的六成)", plan.CeilingMB)
	}
	if plan.XmsMB != 1024 {
		t.Fatalf("xms = %d, want 1024", plan.XmsMB)
	}
}

// 区间必须自洽，否则前端滑块的三个停靠点会互相矛盾。
func TestRecommendMemory_RangeIsMonotonic(t *testing.T) {
	cases := []struct {
		name  string
		total uint64
		mods  int
	}{
		{"大内存多模组", 32256, 253},
		{"大内存少模组", 65536, 5},
		{"中等内存多模组", 16384, 253},
		{"小内存多模组", 8192, 253},
		{"极小内存", 4096, 120},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := RecommendMemory(tc.total, tc.total, tc.mods)
			if plan.MinMB > plan.RecommendedMB || plan.RecommendedMB > plan.MaxMB {
				t.Fatalf("区间乱序: min=%d rec=%d max=%d", plan.MinMB, plan.RecommendedMB, plan.MaxMB)
			}
			if plan.MaxMB > plan.CeilingMB {
				t.Fatalf("max=%d 越过硬件上限 ceiling=%d", plan.MaxMB, plan.CeilingMB)
			}
			if plan.MinMB < floorMemoryMB {
				t.Fatalf("min=%d 低于硬下限 %d", plan.MinMB, floorMemoryMB)
			}
			if plan.XmsMB > plan.RecommendedMB {
				t.Fatalf("xms=%d 大于 xmx=%d", plan.XmsMB, plan.RecommendedMB)
			}
		})
	}
}

// 8 GB 机器跑 253 模组：需求被硬件上限收敛，并且必须留下说明 ——
// 静默给一个 4 GB 会让用户以为「这就是推荐值」。
func TestRecommendMemory_SmallMachineIsCappedWithNote(t *testing.T) {
	plan := RecommendMemory(8192, 4096, 253)

	if plan.CeilingMB != 4096 {
		t.Fatalf("ceiling = %d, want 4096 (8192 - 4096 系统余量)", plan.CeilingMB)
	}
	if plan.RecommendedMB != 4096 {
		t.Fatalf("recommended = %d, want 4096（需求被上限收敛）", plan.RecommendedMB)
	}
	if len(plan.Notes) == 0 {
		t.Fatal("被上限收敛时必须留下说明")
	}
	joined := strings.Join(plan.Notes, " ")
	if !strings.Contains(joined, "硬件上限") {
		t.Fatalf("notes = %v, 应说明是按硬件上限收敛的", plan.Notes)
	}
}

// 读不到物理内存时不能给一个激进值。
func TestRecommendMemory_UnknownTotalFallsBack(t *testing.T) {
	plan := RecommendMemory(0, 0, 253)

	if plan.TotalMB != 0 {
		t.Fatalf("total = %d, 原始值应原样保留为 0", plan.TotalMB)
	}
	if plan.RecommendedMB > 8192*6/10 {
		t.Fatalf("recommended = %d, 未知内存时不应超过 8 GB 机器的上限", plan.RecommendedMB)
	}
	if !strings.Contains(strings.Join(plan.Notes, " "), "未能读取物理内存") {
		t.Fatalf("notes = %v, 应说明内存探测失败", plan.Notes)
	}
}

// 没有模组时也要给得出值（原版 + 加载器）。
func TestRecommendMemory_NoModsStillReturnsPlan(t *testing.T) {
	plan := RecommendMemory(32256, 30000, 0)

	if plan.RecommendedMB != floorMemoryMB {
		t.Fatalf("recommended = %d, want %d", plan.RecommendedMB, floorMemoryMB)
	}
	if !strings.Contains(strings.Join(plan.Notes, " "), "未在 mods/") {
		t.Fatalf("notes = %v, 应说明没有扫到模组", plan.Notes)
	}
}

// 中等档的定义就是「剃掉这两项」，改了必须有人看见。
func TestGameJVMArgs_MediumTierExcludesRiskyFlags(t *testing.T) {
	args := GameJVMArgs()
	joined := strings.Join(args, " ")

	for _, banned := range []string{"AlwaysPreTouch", "DisableExplicitGC"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("中等档不应包含 -XX:+%s（理由见 GameJVMArgs 注释）: %v", banned, args)
		}
	}
	for _, required := range []string{
		"-XX:+UseG1GC",
		"-XX:InitiatingHeapOccupancyPercent=15",
		"-XX:G1NewSizePercent=30",
		"-XX:MaxGCPauseMillis=200",
	} {
		if !strings.Contains(joined, required) {
			t.Fatalf("缺少 %s: %v", required, args)
		}
	}
}

// 拼进 --jvm-args 时参数里不能有空格：内核侧是 clap 的 value_delimiter = ' '，
// 一个空格就会把参数拆散。
func TestJoinJVMArgs_NoSpacesInIndividualArgs(t *testing.T) {
	for _, arg := range GameJVMArgs() {
		if strings.ContainsAny(arg, " \t") {
			t.Fatalf("参数 %q 含空白，会被内核的 value_delimiter 拆错", arg)
		}
	}
	if got := JoinJVMArgs([]string{"-a", "-b"}); got != "-a -b" {
		t.Fatalf("JoinJVMArgs = %q", got)
	}
}

func TestCountMods_MissingDirIsZero(t *testing.T) {
	if n := CountMods(t.TempDir()); n != 0 {
		t.Fatalf("CountMods = %d, want 0（没有 mods/ 不是错误）", n)
	}
}
