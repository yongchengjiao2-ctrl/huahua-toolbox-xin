import type { AppLocale } from "./locales";

type Messages = { skin: string; avatar: string; site: string; classic: string; cat: string; orb: string };

export const personalAppearanceMessages: Record<AppLocale, Messages> = {
    "zh-CN": { skin: "界面主题", avatar: "助手形象", site: "跟随站点", classic: "经典", cat: "花花小猫", orb: "动态球" },
    "en-US": { skin: "Interface theme", avatar: "Assistant appearance", site: "Site default", classic: "Classic", cat: "Huahua kitten", orb: "Animated orb" },
    "fr-FR": { skin: "Thème de l’interface", avatar: "Apparence de l’assistant", site: "Réglage du site", classic: "Classique", cat: "Chaton Huahua", orb: "Orbe animé" },
    "de-DE": { skin: "Oberflächendesign", avatar: "Aussehen des Assistenten", site: "Website-Standard", classic: "Klassisch", cat: "Huahua-Kätzchen", orb: "Animierte Kugel" },
    "ja-JP": { skin: "画面テーマ", avatar: "アシスタントの外見", site: "サイトの設定に従う", classic: "クラシック", cat: "花花の子猫", orb: "アニメーション球体" },
    "ko-KR": { skin: "화면 테마", avatar: "도우미 외형", site: "사이트 기본값", classic: "클래식", cat: "화화 고양이", orb: "움직이는 구체" },
};
