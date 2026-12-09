# Huahua Built-in Yingce Canvas Sidecar (`yingce-engine`)

This directory holds the pure-Go (`CGO_ENABLED=0`) embedded Yingce Canvas sidecar binary:
- `yingce-engine` (Linux amd64)
- `yingce-engine.exe` (Windows amd64)

`core-engine` automatically supervises `yingce-engine` on an ephemeral loopback port, performs single-sign-on (`X-Huahua-SSO-Secret`), locks custom channel editing on the user side, and syncs all admin-configured official models to `CHANNEL_HUAHUA_OFFICIAL` pointing back to Huahua's `/api/v1/yingce/official-gateway/v1`.
