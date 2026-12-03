package service

import (
	"errors"

	"feedchamber/internal/pkg"
	"feedchamber/internal/repository"
)

// MapRepoErr 把仓储层错误翻译成统一业务码。
//
// 住在 core 域而不是 internal/pkg：它依赖 repository.ErrNotFound，而
// repository 已经 import 了 pkg，放进 pkg 会形成循环。
func MapRepoErr(err error, notFoundMsg string) error {
	if errors.Is(err, repository.ErrNotFound) {
		return pkg.NewAppError(pkg.NOT_FOUND, notFoundMsg)
	}
	if errors.Is(err, repository.ErrDuplicate) {
		return pkg.NewAppError(pkg.ALREADY_EXISTS)
	}
	return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
}
