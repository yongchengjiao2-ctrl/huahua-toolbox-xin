import { create } from "zustand";
import { persist } from "zustand/middleware";

import { DEFAULT_LOCALE, isAppLocale, type AppLocale } from "@/i18n/locales";

type LocaleStore = {
    locale: AppLocale;
    setLocale: (locale: AppLocale) => void;
};

/**
 * 界面语言是本设备的小型偏好，保存在 localStorage。
 * 花花画布：首次进入用简体中文，与花花工具箱一致（上游按浏览器语言选，英文系统里会出现工具箱中文、画布英文混排）；
 * 用户在语言菜单里切换后照常按所选语言。
 */
export const useLocaleStore = create<LocaleStore>()(
    persist(
        (set) => ({
            locale: DEFAULT_LOCALE,
            // 写入前校验，防止非法值经同步或旧数据进入 i18next。
            setLocale: (next) => set((state) => (isAppLocale(next) ? { locale: next } : state)),
        }),
        {
            name: "yingce:locale",
            merge: (persisted, current) => {
                const stored = (persisted || {}) as Partial<LocaleStore>;
                return { ...current, locale: isAppLocale(stored.locale) ? stored.locale : current.locale };
            },
        },
    ),
);
