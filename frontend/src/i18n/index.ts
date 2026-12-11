// The languages the app ships, named as in the EFP Portal: English, Simplified
// Chinese with mainland vocabulary, and Traditional Chinese with Hong Kong
// vocabulary (軟件, 伺服器, 預設, 設定, 網絡, 訊息, 檔案), written straight from
// the English, not converted from the Simplified table.
// Each language has its own file; this one picks the text for a key.
import { isMac } from '../platform';
import { en } from './en';
import { hans } from './zh-Hans';
import { hant } from './zh-Hant-HK';
import { fill } from './fill';

export type Lang = 'en' | 'zh-Hans' | 'zh-Hant-HK';

export const languages: Array<{ code: Lang; name: string }> = [
  { code: 'en', name: 'English' },
  { code: 'zh-Hans', name: '简体中文' },
  { code: 'zh-Hant-HK', name: '繁體中文' },
];

export type Key = keyof typeof hans;

const tables: Record<Lang, typeof hans> = { en, 'zh-Hans': hans, 'zh-Hant-HK': hant };

// What reads differently on a Mac: lor has no .exe, the key that seals the
// sign-in is in the keychain, a proxy configuration script is not run, and an
// app opened from where it was unpacked runs from a folder it cannot write to.
const onMac: Record<Lang, Partial<typeof hans>> = {
  'zh-Hans': {
    lorPath: 'lor 的位置',
    welcomePick: '选择 lor',
    portalNoteSecrets: '凭据加密后存在这台电脑上，密钥由你的登录钥匙串保管，不会写进沙盒或项目目录。',
    portalNoteProxy: '工具按“连接器 → 本机 → 代理”中的选择访问网络：默认使用“系统设置”里填写的代理服务器。自动代理配置（PAC）脚本不会被执行。',
    updateBlockedFolder: 'Spark 无法写入自己所在的文件夹。请把它移到“应用程序”文件夹（或你自己的其他文件夹）后重新打开，或从 EFP Portal 下载新版本替换。',
    proxySystemHint: '使用“系统设置”里填写的代理服务器和例外，按每个连接器的地址选择。自动代理配置（PAC）脚本不会被执行。这是默认选项。',
    proxyLocalOnly: '只保存在这台电脑上：不会发送到 EFP Portal，也不会进入助手的沙箱。密码用登录钥匙串保管的密钥加密，保存后不再显示。',
  },
  'zh-Hant-HK': {
    lorPath: 'lor 的位置',
    welcomePick: '選擇 lor',
    portalNoteSecrets: '憑證加密後儲存在這部電腦上，密鑰由你的登入鑰匙圈保管，不會寫入沙盒或項目資料夾。',
    portalNoteProxy: '工具按「連接器 → 本機 → 代理伺服器」的選擇連線：預設使用「系統設定」裏填寫的代理伺服器。自動代理設定（PAC）指令碼不會被執行。',
    updateBlockedFolder: 'Spark 無法寫入自己所在的資料夾。請把它移到「應用程式」資料夾（或你自己的其他資料夾）後重新開啟，或從 EFP Portal 下載新版本取代。',
    proxySystemHint: '使用「系統設定」裏填寫的代理伺服器和例外，按每個連接器的地址選擇。自動代理設定（PAC）指令碼不會被執行。這是預設選項。',
    proxyLocalOnly: '只儲存在這部電腦上：不會傳送到 EFP Portal，也不會進入助手的沙箱。密碼以登入鑰匙圈保管的密鑰加密，儲存後不會再顯示。',
  },
  en: {
    lorPath: 'Location of lor',
    welcomePick: 'Choose lor',
    portalNoteSecrets: 'Credentials are kept on this computer, encrypted with a key in your login keychain. They are never written into the sandbox or the project folder.',
    portalNoteProxy: 'The tools reach the network as chosen under Connectors → This computer → Proxy: by default through the proxy servers entered in System Settings. An automatic proxy configuration (PAC) script is not run.',
    updateBlockedFolder: 'Spark cannot write to its own folder. Move it to the Applications folder (or another folder of yours) and open it again, or download the new version from the EFP Portal and put it in place of this one.',
    proxySystemHint: 'The proxy servers and exceptions entered in System Settings, chosen for each connector\'s addresses. An automatic proxy configuration (PAC) script is not run. The default.',
    proxyLocalOnly: 'Kept on this computer: never sent to the EFP Portal, nor into the assistants\' sandbox. The password is encrypted with a key in your login keychain and never shown again.',
  },
};

/**
 * The language a tag stands for, by the Portal's rule: Chinese splits on
 * script first, then region. Hong Kong, Macau and Taiwan, any zh-Hant and
 * Cantonese get the Traditional interface; a bare zh is Simplified.
 */
export function langForTag(tag: string): Lang | null {
  const parts = tag.trim().toLowerCase().replaceAll('_', '-').split('-').filter(Boolean);
  const [language, ...subtags] = parts;
  if (language === 'en') return 'en';
  if (language === 'yue') return 'zh-Hant-HK';
  if (language !== 'zh') return null;
  if (subtags.includes('hans')) return 'zh-Hans';
  if (subtags.includes('hant')) return 'zh-Hant-HK';
  return subtags.some((s) => s === 'hk' || s === 'mo' || s === 'tw') ? 'zh-Hant-HK' : 'zh-Hans';
}

/** The first of the system's languages the app has; English otherwise. */
export function systemLang(): Lang {
  for (const tag of navigator.languages?.length ? navigator.languages : [navigator.language]) {
    const lang = langForTag(tag);
    if (lang) return lang;
  }
  return 'en';
}

export function translate(lang: Lang, key: Key, vars?: Record<string, string>): string {
  let text: string = (isMac ? onMac[lang][key] : undefined) ?? tables[lang][key] ?? key;
  return vars ? fill(text, vars) : text;
}
