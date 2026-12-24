// 版本更新说明：设置页与「登录后更新提示」共用同一份数据。
// 发版时请在最上方追加新版本条目，并与 version.js / fnos/moyue/manifest 的版本号保持一致。
import { reactive } from 'vue'
import axios from 'axios'
import { API_BASE } from '@/config'
import { APP_VERSION } from './version'

export const releaseNotes = [
  {
    version: '1.0.7',
    date: '2026-12-24',
    changes: [
      '新增「公开书源」：支持搜索古登堡计划、Internet Archive、arXiv、Open Library 等公开书库及自建 OPDS / Calibre-Web，可导入书籍自动入库',
      '新增应用内「App 下载」页面，提供安卓客户端下载入口',
      '优化电脑端阅读界面与翻页效果：新增上下翻页、角翻页，改进阅读进度显示',
      '优化手机端设置、连续滚动阅读及手机浏览器阅读界面兼容性',
      '新增「使用说明」，优化启动脚本与端口访问限制',
      '媒体库与导入按文件夹扫描时，未指定分类可按一级目录名称自动新建分类并归类',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.6',
    date: '2026-12-21',
    changes: [
      '新增用户自定义字体：可上传自有字体并在 EPUB / PDF 阅读器中选用',
      '新增单本书籍字体设置，不同书籍可使用不同字体',
      '新增资源说明：集中展示安卓客户端、飞牛 NAS、Linux 服务端及 Docker 部署资源',
      '优化媒体库文件夹监听：目录授权后自动恢复监听，无需重新保存媒体库或重启应用',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.5',
    date: '2026-11-27',
    changes: [
      '优化阅读页面的排版与交互体验',
      '新增deepseek和讯飞TTS引擎',
      '新增有声书字幕功能',
      '新增书籍多选删除功能',
      '新增字体设置功能',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.4',
    date: '2026-11',
    changes: [
      '优化移动端显示及交互体验',
      '新增安卓端应用',
      '新增书架使用习惯',
      '新增重复书籍检测与清理功能',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.3',
    date: '2026-10',
    changes: [
      '新增「开源说明」设置，展示 MIT 协议与开源地址',
      '优化有声书生成',
      '优化媒体库TXT,MD文件解析',
      '优化手机端阅读器的排版',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.2',
    date: '2026-10',
    changes: [
      '优化数据库高可用配置',
      '新增 mobi 格式支持',
      '新增媒体库功能扫描模块',
      '优化手机端书籍详情页面展示效果',
      '新增导入数据时指定分类的功能',
      '新增阅读页朗读功能'
    ]
  },
  {
    version: '1.0.1',
    date: '2026-09',
    changes: [
      'Edge TTS 后端改为 Go 原生直连，规避受限网络 403 问题',
      '优化阅读进度同步与书架性能',
      '修复若干已知问题'
    ]
  },
  {
    version: '1.0.0',
    date: '2026-08',
    changes: [
      '首个正式版本发布',
      '支持 EPUB / PDF / MOBI / AZW3 / CBZ / 有声书等多种格式',
      '在线阅读器：目录导航、翻页、进度保存、阅读偏好',
      '云端 / 本地引擎语音合成（TTS）与有声书生成',
      '阅读统计、划线批注、账号与外观设置'
    ]
  }
]

// 弹窗全局状态：登录成功或已登录启动时触发，由 App.vue 统一渲染
export const releaseNotesPopup = reactive({ visible: false })

let checking = false

export function getCurrentRelease() {
  return releaseNotes.find((item) => item.version === APP_VERSION)
}

// 已读状态存服务端 Setting 表（按账号），不受浏览器缓存 / 设备影响
export async function maybeOpenReleaseNotes() {
  if (!getCurrentRelease() || checking) return
  checking = true
  try {
    const { data } = await axios.get(`${API_BASE}/settings`)
    if (data?.release_notes_seen === APP_VERSION) return
    releaseNotesPopup.visible = true
  } catch {
    // 读取失败时不打扰用户，下次启动或登录再判断
  } finally {
    checking = false
  }
}

// 关闭弹窗即记录当前版本已读；失败时下次启动或登录仍会提示
export function markReleaseNotesSeen() {
  return axios.put(`${API_BASE}/settings`, { release_notes_seen: APP_VERSION }).catch(() => {})
}
