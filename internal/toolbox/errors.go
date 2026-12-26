package toolbox

import "errors"

// 解析与安装阶段的哨兵错误。
var (
	ErrCapabilityUnknown     = errors.New("未知能力")
	ErrCapabilityUnavailable = errors.New("能力不可用：无已安装工具且无可用安装配方")
	ErrNoRecipe              = errors.New("工具没有安装配方")
	ErrProvisionFailed       = errors.New("工具自动安装失败")
	ErrToolMissing           = errors.New("工具不存在")
)

// registryError 包装注册表校验错误。
func registryError(name, msg string) error {
	return errors.New("注册表校验失败（" + name + "）：" + msg)
}
