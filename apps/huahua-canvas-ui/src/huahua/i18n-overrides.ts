// 花花画布文案覆盖：只覆盖含上游品牌名、或花花需要改名的键；其他文案照用上游。
// 组件里写死的中文「影策」由构建插件 huahuaBrandText 统一替换（build/huahua-deploy.ts）。
import type { i18n as I18n } from "i18next";

import type { AppLocale } from "@/i18n/locales";

type Overrides = Record<string, unknown>;

const BRAND: Record<AppLocale, string> = {
    "zh-CN": "花花画布",
    "en-US": "HuahuaCanvas",
    "fr-FR": "HuahuaCanvas",
    "de-DE": "HuahuaCanvas",
    "ja-JP": "花花画布",
    "ko-KR": "HuahuaCanvas",
};

const OVERRIDES: Record<AppLocale, Overrides> = {
    "zh-CN": {
        settings: { sections: { profile: { description: "头像与空间积分" }, "legacy-data": { label: "旧版画布数据", description: "重新检查并迁移旧版画布" } } },
        nav: { pageTitles: { about: "关于与开源许可" } },
        account: { welcome: { storyLabel: "花花画布创作之旅" }, settings: { profile: { description: "管理你在画布里的头像，查看空间积分。", huahuaTitle: "账号由花花工具箱管理", huahuaHint: "昵称、密码、邮箱和手机号请在花花工具箱里修改，重新打开画布后自动同步。" } } },
        canvasA: { skillLibrary: { defaultAuthor: "花花创作者" } },
    },
    "en-US": {
        settings: { sections: { profile: { description: "Avatar and space credits" }, "legacy-data": { label: "Legacy canvas data", description: "Check for and migrate old canvases" } } },
        nav: { pageTitles: { about: "About & licenses" } },
        account: { welcome: { storyLabel: "The HuahuaCanvas creative journey" }, settings: { profile: { description: "Manage your canvas avatar and check your space credits.", huahuaTitle: "Your account is managed in Huahua Toolbox", huahuaHint: "Change your name, password, email and phone in Huahua Toolbox. Reopen the canvas to sync." } } },
        canvasA: { skillLibrary: { defaultAuthor: "Huahua creator" } },
    },
    "fr-FR": {
        settings: { sections: { profile: { description: "Avatar et crédits" }, "legacy-data": { label: "Anciennes données", description: "Rechercher et migrer les anciens canevas" } } },
        nav: { pageTitles: { about: "À propos et licences" } },
        account: { welcome: { storyLabel: "Le parcours créatif HuahuaCanvas" }, settings: { profile: { description: "Gérez votre avatar et consultez vos crédits.", huahuaTitle: "Votre compte est géré dans Huahua Toolbox", huahuaHint: "Modifiez votre nom, mot de passe, e-mail et téléphone dans Huahua Toolbox, puis rouvrez le canevas." } } },
        canvasA: { skillLibrary: { defaultAuthor: "Créateur Huahua" } },
    },
    "de-DE": {
        settings: { sections: { profile: { description: "Avatar und Guthaben" }, "legacy-data": { label: "Alte Canvas-Daten", description: "Alte Canvases suchen und übernehmen" } } },
        nav: { pageTitles: { about: "Info & Lizenzen" } },
        account: { welcome: { storyLabel: "Die kreative Reise mit HuahuaCanvas" }, settings: { profile: { description: "Verwalte deinen Avatar und sieh dein Guthaben ein.", huahuaTitle: "Dein Konto wird in Huahua Toolbox verwaltet", huahuaHint: "Ändere Name, Passwort, E-Mail und Telefon in Huahua Toolbox und öffne das Canvas erneut." } } },
        canvasA: { skillLibrary: { defaultAuthor: "Huahua-Creator" } },
    },
    "ja-JP": {
        settings: { sections: { profile: { description: "アバターとクレジット" }, "legacy-data": { label: "旧バージョンのデータ", description: "旧キャンバスを確認して移行" } } },
        nav: { pageTitles: { about: "概要とライセンス" } },
        account: { welcome: { storyLabel: "花花画布の創作の旅" }, settings: { profile: { description: "アバターの管理とクレジットの確認ができます。", huahuaTitle: "アカウントは花花ツールボックスで管理されます", huahuaHint: "名前、パスワード、メール、電話番号は花花ツールボックスで変更し、キャンバスを開き直してください。" } } },
        canvasA: { skillLibrary: { defaultAuthor: "花花クリエイター" } },
    },
    "ko-KR": {
        settings: { sections: { profile: { description: "아바타와 크레딧" }, "legacy-data": { label: "이전 버전 데이터", description: "이전 캔버스 확인 및 이전" } } },
        nav: { pageTitles: { about: "정보 및 라이선스" } },
        account: { welcome: { storyLabel: "HuahuaCanvas 창작 여정" }, settings: { profile: { description: "아바타를 관리하고 크레딧을 확인하세요.", huahuaTitle: "계정은 화화 툴박스에서 관리됩니다", huahuaHint: "이름, 비밀번호, 이메일, 전화번호는 화화 툴박스에서 변경한 뒤 캔버스를 다시 여세요." } } },
        canvasA: { skillLibrary: { defaultAuthor: "Huahua 크리에이터" } },
    },
};

export function huahuaBrandFor(locale: string): string {
    return BRAND[locale as AppLocale] ?? BRAND["zh-CN"];
}

/** 深度合并进各语言的 translation 命名空间；i18n 初始化后调用一次。 */
export function applyHuahuaMessageOverrides(i18n: I18n) {
    for (const [locale, overrides] of Object.entries(OVERRIDES)) {
        i18n.addResourceBundle(locale, "translation", overrides, true, true);
    }
}
