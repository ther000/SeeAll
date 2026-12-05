//go:build !windows

package system

import "errors"

const (
	PowerPlanSaver    = "saver"
	PowerPlanBalanced = "balanced"
	PowerPlanHigh     = "high"
)

func ActivePowerPlan() string     { return "" }
func SetPowerPlan(string) error   { return errors.New("当前系统不支持切换电源模式") }
