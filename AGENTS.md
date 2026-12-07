# Development Philosophy

## Communication Style

用 STE 规范输出

## 测试环境

服务器：xlqy
访问方式：ssh免密登录
部署位置：~/projects/EchoJoyAIGateway

## Worktree 管理

必须使用 `herdr worktree` 管理本仓库的 Git worktree，不得直接使用 `git worktree add` 或 `git worktree remove`。

### 创建 worktree

```bash
herdr worktree create --cwd . --branch <branch-name> [--base <ref>] [--path <path>] [--label <text>] [--focus | --no-focus]
```

- 目标仓库：用 `--cwd <path>` 或 `--workspace <id>` 指定父仓库。
- 分支行为：`--branch` 指向已有本地分支时直接检出；否则从 `--base`（未指定时为 `HEAD`）创建新分支。
- 目录位置：未传 `--path` 时，默认创建在 `<worktrees.directory>/<repo>/<branch-slug>`（`worktrees.directory` 默认值为 `~/.herdr/worktrees`）。
- 焦点行为：默认不切换焦点（等同 `--no-focus`）；传入 `--focus` 时切换到新工作区。
- 返回结果：JSON 输出中的 `.result.workspace.workspace_id` 为新工作区 ID，删除时使用该 ID。

### 删除 worktree

1. 查询目标 worktree 的 `open_workspace_id`：
   ```bash
   herdr worktree list --cwd .
   ```
   若目标 worktree 未在 Herdr 中打开，先执行 `herdr worktree open --cwd . --branch <branch-name>`（或 `--path <path>`）获取 `workspace_id`。
2. 删除 worktree 检出目录并关闭对应工作区：
   ```bash
   herdr worktree remove --workspace <workspace_id> [--force]
   ```

- 脏工作区：存在未提交变更且 Git 拒绝删除时，必须显式加 `--force`（执行前先确认变更是否需要保留）。
- 分支保留：`herdr worktree remove` 底层执行 `git worktree remove`，**从不删除 Git 分支**；如需清理分支，删除 worktree 后手动执行 `git branch -d <branch-name>`。
- 与 `workspace close` 的区别：`herdr workspace close` 仅关闭 Herdr 界面状态，不会删除磁盘上的 worktree 检出。
- 仓库信任：仅在用户已独立验证其他用户拥有的仓库时，才传入 `--trust-repository`，不得作为常规重试参数使用。
