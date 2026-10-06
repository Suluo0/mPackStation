package service

import (
	"context"
	"log/slog"

	"mpackstation/internal/store"
)

// noteAction 记一条「动作发起」留痕（C4）。
//
// 此前 activities 表里全是**实体变更**（包 CRUD、模组增删、冲突状态、目录重建），
// 一条「用户发起了什么动作」都没有 —— 于是回看时只能看到结果，看不到意图：
// 「解析过一次」和「装过一次」在表里不留痕迹，只有模组行在默默变化。
//
// 口径（用户 2026-10-06）：只有**产生后端处理的交互**才记，前端切菜单、展开
// 收起一律不记；导入这类批量动作只写一条汇总，不逐条写。
func (a *API) noteAction(ctx context.Context, packID, action, text string, detail map[string]any, requestID string) {
	if a == nil || a.repo == nil || packID == "" {
		return
	}
	rec := store.ActivityRecord{
		ID: newID("activity"), PackID: packID, Kind: "pack",
		Action: action, Text: text, At: a.nowMillis(),
	}
	if err := a.repo.AddActivity(ctx, rec, detail, requestID); err != nil {
		slog.Warn("activity note failed", "pack_id", packID, "action", action, "err", err.Error())
	}
}
