//go:build !identity_mock
// +build !identity_mock

package main

// bootstrapAdminAddress 首任管理员的可信链上地址。
// 正式部署前必须填写 Org1 admin1 的实际链上地址。
// 未配置时，管理员初始化及管理操作默认拒绝。
const bootstrapAdminAddress = "fc3de2a5a3f73ce19f11041dfbd7a4b667ad45f6"
