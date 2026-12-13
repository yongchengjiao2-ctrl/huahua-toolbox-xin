# 花花站长后台 (`apps/webmaster-admin`)

网页 `/admin/` 与桌面端共用的站长后台，仅管理员可登录。

| 页面 | 内容 |
| --- | --- |
| 总览 | 用户 / 付费会员 / 收入 / 待回复 / 下载；「待处理」只列需要动手的事，并写明怎么处理 |
| 用户 | 每个用户的注册时间、客户端版本、最近登录、登录端与机器、档位与到期天数、登录失败原因；可筛选、强制下线、禁用 |
| 会员档位 | 首月免费 / 月度 / 年度 / 团队旗舰 / 已到期 各有多少人（实时取自用户数据），价格、手动发放、工具收费 |
| 用户沟通 · Bug 反馈 · 联系我们 | 实时客服、反馈回执、留言与对外联系方式 |
| 公告 · 网站与版本 · 支付与登录 | 公告发布、站点与安装包、收款渠道与微信/Google 登录（小卡片，配置后只显示状态） |

用户数据来自 `GET /api/v1/webmaster/users/board`。客户端版本在桌面端检查更新（`/api/v1/site/updates/check`）时按登录账号自动记录。

## 手机短信验证码

站长在「支付与登录 → 短信验证码」配置 HTTPS Webhook。网页入口为 `/website/#register-sms`，客户端在「注册绑定」选择手机短信注册。原有账号密码和本机绑定码入口仍可使用。

- 管理员凭登录令牌调用 `GET /api/v1/portal/admin/sms-config` 查看状态。使用 PUT 保存 JSON 字段 `url`、`token`、`signName`、`templateCode`。同地址留空 token 保留密钥，提交 `{"reset":true}` 恢复环境变量配置。加密文件 `usportal_sms.enc` 和原服务的主密钥须一并备份。
- `POST /api/v1/portal/sms/send` 请求体为 `{"phone":"手机号","scene":"register"}`。发送服务须接收 HTTPS POST JSON，字段包括 provider、phone、scene、code、signName、templateCode、ttlSeconds、timestamp。用约定密钥对原始请求体计算 HMAC-SHA256，十六进制小写签名位于 X-Huahua-SMS-Signature。仅成功受理时返回 2xx。网关须转换为运营商模板请求，不能直接填写云厂商控制台链接。
- `POST /api/v1/portal/auth/register` 提交 username、password、phone、smsCode 和可选 displayName。验证码有效期 5 分钟，重发间隔 60 秒。生产环境不应启用开发回显。
