// 花花画布：显示大文件首次下载的进度和失败原因（HC-19，见 resource-download.ts）。
import { App } from "antd";
import { useEffect } from "react";

import { onHuahuaResourceNotice, watchHuahuaResourceFailures } from "./resource-download";

const MESSAGE_KEY = "huahua-resource";

export function HuahuaResourceNotice() {
    const { message } = App.useApp();
    useEffect(() => {
        const stopNotice = onHuahuaResourceNotice((notice) => {
            if (notice.type === "done") message.destroy(MESSAGE_KEY);
            else if (notice.type === "loading") message.loading({ key: MESSAGE_KEY, content: notice.content, duration: 0 });
            else message.error({ key: MESSAGE_KEY, content: notice.content, duration: 6 });
        });
        const stopErrors = watchHuahuaResourceFailures();
        return () => {
            stopNotice();
            stopErrors();
        };
    }, [message]);
    return null;
}
