package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"feedchamber/internal/plugin"

	"github.com/spf13/cobra"
)

// pluginContractCmd 把插件契约导出成 JSON，供作者侧工具（packages/plugin-cli）
// 与文档派生。产物进版本库：契约变了 diff 就会显示，忘记同步作者侧会立刻可见。
var pluginContractCmd = &cobra.Command{
	Use:   "plugin-contract",
	Short: "导出插件契约（钩子 / 能力 / 宿主 API）到 packages/plugin-cli/contract.json",
	RunE: func(cmd *cobra.Command, args []string) error {
		out := pluginContractOut
		if out == "" {
			out = filepath.Join("..", "..", "packages", "plugin-cli", "contract.json")
		}
		// 缩进用 Tab 而不是两个空格：产物要过 biome 的 format 检查，
		// 而仓库的 biome 约定是 Tab。写成空格会让 make swag-check 每次都
		// 因为「格式化差异」变红，把真正的契约漂移淹掉。
		raw, err := json.MarshalIndent(plugin.PluginContract(), "", "\t")
		if err != nil {
			return fmt.Errorf("序列化插件契约失败: %w", err)
		}
		raw = append(raw, '\n')
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return fmt.Errorf("创建输出目录失败: %w", err)
		}
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			return fmt.Errorf("写入插件契约失败: %w", err)
		}
		fmt.Printf("✅ 插件契约已导出 → %s\n", out)
		return nil
	},
}

var pluginContractOut string

func init() {
	pluginContractCmd.Flags().StringVar(&pluginContractOut, "out", "", "输出路径（缺省 packages/plugin-cli/contract.json）")
	RootCmd.AddCommand(pluginContractCmd)
}
