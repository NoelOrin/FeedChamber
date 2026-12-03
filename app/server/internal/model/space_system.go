package model

// DarkZoneSlug 是「暗区」系统版面的 slug（seed 时幂等创建，见 server/seed_spaces.go）。
//
// 放在 model 而不是某个业务域：它描述的是版面的**身份标识**，
// 内容域（发帖路由到暗区）与运营域（动议面板）都要用它，
// 而两者之间不允许互相依赖。
const DarkZoneSlug = "dark-zone"
