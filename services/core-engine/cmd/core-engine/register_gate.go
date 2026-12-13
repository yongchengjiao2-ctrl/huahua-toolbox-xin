package main

// serverDirectRegisterForTests 只在测试进程里被 TestMain 打开。
// 正式服务器上用户名直接注册一律返回 410，新用户必须走官网邮箱验证或 Google 登录。
var serverDirectRegisterForTests = false
