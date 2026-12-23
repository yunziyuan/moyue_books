<template>
  <div class="sources-page">
    <!-- 顶部 tab（嵌入媒体库页面时由外层统一提供，隐藏此栏） -->
    <div v-if="!embedded" class="sources-bar">
      <nav class="sources-nav">
        <div
          class="nav-item"
          :class="{ active: activeTab === 'find' }"
          @click="activeTab = 'find'"
        >
          <el-icon :size="18"><Search /></el-icon>
          <span>找书</span>
        </div>
        <div
          class="nav-item"
          :class="{ active: activeTab === 'manage' }"
          @click="activeTab = 'manage'"
        >
          <el-icon :size="18"><Connection /></el-icon>
          <span>书源管理</span>
        </div>
      </nav>
      <el-button v-if="activeTab === 'manage'" type="primary" @click="openAdd">
        <el-icon><Plus /></el-icon> 添加书源
      </el-button>
    </div>

    <!-- 找书 -->
    <div v-show="activeTab === 'find'" class="find-panel">
      <div class="hero cardIn">
        <div class="hero-head">
          <div class="hero-title">公开书源</div>
          <div class="sub-nav">
            <button
              type="button"
              class="sub-nav-item"
              :class="{ active: findMode === 'search' }"
              @click="switchFindMode('search')"
            >
              统一搜书
            </button>
            <button
              type="button"
              class="sub-nav-item"
              :class="{ active: findMode === 'browse' }"
              @click="switchFindMode('browse')"
            >
              目录浏览
            </button>
          </div>
        </div>
        <div class="hero-desc">
          从古登堡计划、Internet Archive、arXiv、Open Library、电子书下载宝库或自建 OPDS 书库搜索电子书，离线阅读。
          支持直链下载的书源可一键导入书架；跳转型书源会打开原站下载页，下载后拖入「导入图书」即可。请仅获取有权使用的公开资源。
        </div>

        <div class="find-controls">
          <el-input
            v-model="query"
            size="large"
            placeholder="输入书名或作者，回车搜索全部已启用书源"
            clearable
            @keyup.enter="doSearch"
          >
            <template #prefix><el-icon><Search /></el-icon></template>
            <template #append>
              <el-button type="primary" :loading="searching" @click="doSearch">搜索</el-button>
            </template>
          </el-input>
        </div>

        <!-- 来源勾选（统一搜书模式） -->
        <div v-if="findMode === 'search'" class="scope-row">
          <span class="scope-label">搜索范围</span>
          <div class="scope-chips">
            <el-checkbox
              v-for="s in allSources"
              :key="s.key"
              v-model="selectedScopes[s.key]"
              class="scope-chip"
              :title="s.description || s.url"
            >
              {{ s.name }}
              <em v-if="!s.builtin" class="mine-tag">自建</em>
            </el-checkbox>
          </div>
          <el-button link type="primary" size="small" class="scope-manage" @click="activeTab = 'manage'">
            管理书源
          </el-button>
        </div>

        <!-- 目录浏览控制 -->
        <div v-else class="browse-controls">
          <el-select v-model="browseSourceId" placeholder="选择可浏览的书源" style="width: 220px" @change="browseRoot">
            <el-option
              v-for="s in browsableSources"
              :key="s.key"
              :label="s.name"
              :value="s.key"
            />
          </el-select>
          <el-input
            v-model="browseQuery"
            placeholder="书源内搜索（可选）"
            clearable
            style="max-width: 280px"
            @keyup.enter="doBrowseSearch"
          >
            <template #prefix><el-icon><Search /></el-icon></template>
            <template #append>
              <el-button @click="doBrowseSearch">搜索</el-button>
            </template>
          </el-input>
          <div class="breadcrumbs">
            <el-button link type="primary" size="small" @click="browseTo(0)">根目录</el-button>
            <template v-for="(crumb, idx) in browseStack.slice(1)" :key="idx">
              <span class="crumb-sep">/</span>
              <el-button link type="primary" size="small" @click="browseTo(idx)">
                {{ crumb.title }}
              </el-button>
            </template>
          </div>
        </div>
      </div>

      <!-- 统一搜书结果 -->
      <div v-if="findMode === 'search'" class="result-groups">
        <div v-if="searching && !searchResult" class="empty-tip">
          <el-icon class="is-loading"><Loading /></el-icon> 正在并发搜索书源...
        </div>
        <div v-else-if="searchResult" v-for="group in searchResult.sources" :key="group.source_id" class="result-group cardIn">
          <div class="group-head">
            <span class="group-name">{{ group.source_name }}</span>
            <span class="group-count" v-if="group.publications.length">{{ group.publications.length }} 本</span>
            <span class="group-error" v-if="group.error">{{ group.error }}</span>
            <span class="group-empty" v-else-if="searched && !group.publications.length">没有匹配结果</span>
          </div>
          <div v-if="group.publications.length" class="pub-grid">
            <div v-for="pub in group.publications" :key="pub.source_id + '|' + (pub.id || pub.title)" class="pub-card">
              <div class="pub-cover">
                <img
                  v-if="coverOf(pub)"
                  :src="coverOf(pub)"
                  :alt="pub.title"
                  loading="lazy"
                  @error="onCoverError"
                />
                <div v-else class="cover-fallback">{{ (pub.title || '?').slice(0, 1) }}</div>
              </div>
              <div class="pub-body">
                <div class="pub-title" :title="pub.title">{{ pub.title }}</div>
                <div class="pub-author" v-if="pub.author">{{ pub.author }}</div>
                <div class="pub-summary" v-if="pub.summary">{{ pub.summary }}</div>
                <div class="pub-meta">
                  <el-tag v-if="pub.access && pub.access !== 'unknown'" size="small" effect="plain">
                    {{ accessLabel(pub.access) }}
                  </el-tag>
                  <el-tag v-for="a in pub.acquisitions.slice(0, 3)" :key="a.href" size="small" type="success" effect="plain">
                    {{ a.label }}
                  </el-tag>
                  <el-tag v-for="f in pub.formats || []" :key="f" size="small" effect="plain">
                    {{ f }}
                  </el-tag>
                </div>
                <div class="pub-actions">
                  <template v-if="pub.can_import && pub.acquisitions.length">
                    <el-button
                      type="primary"
                      size="small"
                      :loading="busyKey === actionKey(pub, pub.acquisitions[0])"
                      @click="importPub(pub, pub.acquisitions[0])"
                    >
                      下载 {{ pub.acquisitions[0].label }}
                    </el-button>
                    <el-dropdown v-if="pub.acquisitions.length > 1" @command="(acq) => importPub(pub, acq)">
                      <el-button size="small">
                        其他格式<el-icon class="el-icon--right"><ArrowDown /></el-icon>
                      </el-button>
                      <template #dropdown>
                        <el-dropdown-menu>
                          <el-dropdown-item
                            v-for="acq in pub.acquisitions.slice(1)"
                            :key="acq.href"
                            :command="acq"
                          >
                            {{ acq.label }}
                          </el-dropdown-item>
                        </el-dropdown-menu>
                      </template>
                    </el-dropdown>
                  </template>
                  <el-button
                    v-else-if="pub.can_import && pub.source_id === 'archive' && pub.id"
                    size="small"
                    :loading="formatLoading === actionKey(pub)"
                    @click="loadFormats(pub)"
                  >
                    查看下载格式
                  </el-button>
                  <el-button v-else-if="pub.url" size="small" @click="openExternal(pub.url)">
                    {{ (pub.formats && pub.formats.length) ? '前往网盘下载' : '前往官方站点' }}
                  </el-button>
                </div>
              </div>
            </div>
          </div>
        </div>
        <div v-else-if="searched" class="empty-tip">输入关键词开始搜书</div>
      </div>

      <!-- 目录浏览结果 -->
      <div v-else class="browse-panel cardIn">
        <div v-if="browseLoading" class="empty-tip">
          <el-icon class="is-loading"><Loading /></el-icon> 正在加载目录...
        </div>
        <div v-else-if="browseError" class="empty-tip error">{{ browseError }}</div>
        <template v-else-if="browsePage">
          <div class="group-head" v-if="browsePage.title">{{ browsePage.title }}</div>
          <div v-if="browsePage.navigation.length" class="nav-list">
            <div
              v-for="item in browsePage.navigation"
              :key="item.href"
              class="nav-card"
              @click="browsePush(item)"
            >
              <el-icon><Folder /></el-icon>
              <span>{{ item.title }}</span>
              <el-icon class="nav-arrow"><ArrowRight /></el-icon>
            </div>
          </div>
          <div v-if="browsePage.publications.length" class="pub-grid">
            <div v-for="pub in browsePage.publications" :key="pub.title + '|' + (pub.acquisitions[0]?.href || '')" class="pub-card">
              <div class="pub-cover">
                <img
                  v-if="coverOf(pub)"
                  :src="coverOf(pub)"
                  :alt="pub.title"
                  loading="lazy"
                  @error="onCoverError"
                />
                <div v-else class="cover-fallback">{{ (pub.title || '?').slice(0, 1) }}</div>
              </div>
              <div class="pub-body">
                <div class="pub-title" :title="pub.title">{{ pub.title }}</div>
                <div class="pub-author" v-if="pub.author">{{ pub.author }}</div>
                <div class="pub-summary" v-if="pub.summary">{{ pub.summary }}</div>
                <div class="pub-meta">
                  <el-tag v-for="a in pub.acquisitions.slice(0, 3)" :key="a.href" size="small" type="success" effect="plain">
                    {{ a.label }}
                  </el-tag>
                  <el-tag v-for="f in pub.formats || []" :key="f" size="small" effect="plain">
                    {{ f }}
                  </el-tag>
                </div>
                <div class="pub-actions" v-if="pub.acquisitions.length">
                  <el-button
                    type="primary"
                    size="small"
                    :loading="busyKey === actionKey(pub, pub.acquisitions[0])"
                    @click="importPub(pub, pub.acquisitions[0])"
                  >
                    下载 {{ pub.acquisitions[0].label }}
                  </el-button>
                  <el-dropdown v-if="pub.acquisitions.length > 1" @command="(acq) => importPub(pub, acq)">
                    <el-button size="small">其他格式<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item v-for="acq in pub.acquisitions.slice(1)" :key="acq.href" :command="acq">
                          {{ acq.label }}
                        </el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                </div>
              </div>
            </div>
          </div>
          <div v-if="!browsePage.navigation.length && !browsePage.publications.length" class="empty-tip">
            此目录为空
          </div>
          <div v-if="browsePage.next" class="next-page">
            <el-button @click="browseNext" :loading="browseLoading">加载下一页</el-button>
          </div>
        </template>
      </div>
    </div>

    <!-- 书源管理 -->
    <div v-show="activeTab === 'manage'" class="manage-panel">
      <div class="manage-block cardIn">
        <div class="block-title">内置公开书源</div>
        <div class="block-desc">由系统维护，按需开启；默认仅启用免登录且可直接下载的来源。</div>
        <div class="source-row" v-for="s in sourceList.builtin" :key="s.key">
          <div class="source-info">
            <div class="source-name">{{ s.name }}</div>
            <div class="source-sub">{{ s.description }}</div>
          </div>
          <el-switch v-model="enabledMap[s.key]" @change="saveEnabled" />
        </div>
      </div>

      <div class="manage-block cardIn">
        <div class="block-title">我的 OPDS 书库</div>
        <div class="block-desc">
          支持 Calibre-Web / Calibre 内容服务器等标准 OPDS 1.x 目录，可填写用户名与密码（HTTP Basic）。
          也可整段粘贴「名称 / 地址 / 用户名 / 密码」连接信息。
        </div>
        <div v-if="!sourceList.custom.length" class="empty-tip">还没有自定义书源，点击右上角「添加书源」接入自己的书库</div>
        <div class="source-row" v-for="s in sourceList.custom" :key="s.key">
          <div class="source-info">
            <div class="source-name">
              {{ s.name }}
              <el-tag v-if="s.has_auth" size="small" effect="plain">需登录</el-tag>
            </div>
            <div class="source-sub">{{ s.url }}</div>
          </div>
          <div class="source-ops">
            <el-switch v-model="enabledMap[s.key]" @change="saveEnabled" />
            <el-button link type="primary" size="small" @click="openEdit(s)">编辑</el-button>
            <el-button link type="danger" size="small" @click="removeSource(s)">删除</el-button>
          </div>
        </div>
      </div>
    </div>

    <!-- 添加 / 编辑书源 -->
    <el-dialog
      v-model="dialogVisible"
      :title="editingId ? '编辑书源' : '添加 OPDS 书源'"
      width="520px"
      destroy-on-close
    >
      <div class="paste-box" v-if="!editingId">
        <el-input
          v-model="connectionText"
          type="textarea"
          :rows="3"
          placeholder="粘贴连接信息，例如：&#10;名称：我的书库&#10;地址：https://books.example.com/opds&#10;用户名：reader&#10;密码：••••"
          @input="onConnectionInput"
        />
      </div>
      <el-form :model="form" label-width="76px" class="source-form">
        <el-form-item label="名称">
          <el-input v-model="form.name" placeholder="例如：我的书库" />
        </el-form-item>
        <el-form-item label="OPDS 地址">
          <el-input v-model="form.url" placeholder="https://books.example.com/opds" />
        </el-form-item>
        <el-form-item label="用户名">
          <el-input v-model="form.username" placeholder="可选" autocomplete="off" />
        </el-form-item>
        <el-form-item label="密码">
          <el-input v-model="form.password" type="password" show-password placeholder="可选" autocomplete="new-password" />
        </el-form-item>
      </el-form>
      <div class="test-result" v-if="testResult">
        <el-tag :type="testResult.ok ? 'success' : 'danger'" effect="plain">
          {{ testResult.ok ? '连接成功' : '连接失败' }}
        </el-tag>
        <span v-if="testResult.ok">
          {{ testResult.title || 'OPDS 目录' }}
          <em v-if="!testResult.searchable">（未发现搜索入口，仍可逐页浏览目录）</em>
        </span>
        <span v-else>{{ testResult.error }}</span>
      </div>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button :loading="testing" @click="testConnection">测试连接</el-button>
        <el-button type="primary" :loading="saving" @click="saveSource">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import bookSourceApi from '@/api/bookSource'

const props = defineProps({
  embedded: { type: Boolean, default: false },
  tab: { type: String, default: '' }
})
const emit = defineEmits(['update:tab'])

const localTab = ref('find')
const activeTab = computed({
  get: () => (props.embedded && props.tab ? props.tab : localTab.value),
  set: (v) => {
    if (props.embedded) emit('update:tab', v)
    else localTab.value = v
  }
})
const findMode = ref('search')
const sourceList = reactive({ builtin: [], custom: [] })
const enabledMap = reactive({})
const selectedScopes = reactive({})

const query = ref('')
const searching = ref(false)
const searched = ref(false)
const searchResult = ref(null)
const busyKey = ref('')
const formatLoading = ref('')

const browseSourceId = ref('')
const browseQuery = ref('')
const browseLoading = ref(false)
const browseError = ref('')
const browsePage = ref(null)
const browseStack = ref([])

const dialogVisible = ref(false)
const editingId = ref(null)
const saving = ref(false)
const testing = ref(false)
const testResult = ref(null)
const connectionText = ref('')
const form = reactive({ name: '', url: '', username: '', password: '' })

const allSources = computed(() => [
  ...sourceList.builtin.map((s) => ({ ...s, key: s.key })),
  ...sourceList.custom.map((s) => ({ ...s, key: s.key }))
])
const browsableSources = computed(() => allSources.value.filter((s) => s.supports_browse))

async function loadSources() {
  try {
    const res = await bookSourceApi.list()
    sourceList.builtin = res.data.builtin || []
    sourceList.custom = res.data.custom || []
    for (const s of allSources.value) {
      enabledMap[s.key] = s.enabled
      if (selectedScopes[s.key] === undefined) selectedScopes[s.key] = s.enabled
    }
    if (!browsableSources.value.some((s) => s.key === browseSourceId.value)) {
      browseSourceId.value = browsableSources.value[0]?.key || ''
    }
  } catch (e) {
    ElMessage.error('加载书源列表失败')
  }
}

async function saveEnabled() {
  const enabled = {}
  for (const [key, val] of Object.entries(enabledMap)) enabled[key] = val
  try {
    const res = await bookSourceApi.updateEnabled(enabled)
    sourceList.builtin = res.data.builtin || []
    sourceList.custom = res.data.custom || []
    for (const s of allSources.value) {
      enabledMap[s.key] = s.enabled
      selectedScopes[s.key] = s.enabled
    }
  } catch {
    ElMessage.error('保存书源开关失败')
    loadSources()
  }
}

function selectedSourceKeys() {
  const keys = allSources.value.filter((s) => selectedScopes[s.key]).map((s) => s.key)
  if (keys.length) return keys
  // 未勾选任何源时使用当前启用集合，避免误发空请求
  return allSources.value.filter((s) => enabledMap[s.key]).map((s) => s.key)
}

async function doSearch() {
  const q = query.value.trim()
  if (!q) {
    ElMessage.info('请输入书名或作者')
    return
  }
  const sources = selectedSourceKeys()
  if (!sources.length) {
    ElMessage.info('请先在「书源管理」中启用至少一个书源')
    return
  }
  searching.value = true
  searched.value = true
  try {
    const res = await bookSourceApi.search({ q, sources: sources.join(','), limit: 24 })
    const data = res.data || {}
    searchResult.value = {
      ...data,
      sources: asArray(data.sources).map((s) => ({
        ...s,
        publications: asArray(s.publications).map(normalizePublication)
      }))
    }
  } catch {
    ElMessage.error('搜索失败，请稍后重试')
  } finally {
    searching.value = false
  }
}

function switchFindMode(mode) {
  if (findMode.value === mode) return
  findMode.value = mode
  if (mode === 'browse' && !browsePage.value) browseRoot()
}

async function browseLoad(url = '', q = '') {
  if (!browseSourceId.value) return
  browseLoading.value = true
  browseError.value = ''
  try {
    const params = { source_id: browseSourceId.value }
    if (url) params.url = url
    if (q) params.q = q
    const res = await bookSourceApi.browse(params)
    const data = res.data || {}
    browsePage.value = {
      ...data,
      navigation: asArray(data.navigation),
      publications: asArray(data.publications).map(normalizePublication)
    }
  } catch (e) {
    browseError.value = e.response?.data?.error || '无法加载该书源目录'
    browsePage.value = null
  } finally {
    browseLoading.value = false
  }
}

function browseRoot() {
  browseStack.value = []
  browsePage.value = null
  browseLoad()
}

function browsePush(item) {
  browseStack.value.push({ title: item.title, url: item.href })
  browseLoad(item.href)
}

function browseTo(idx) {
  const crumb = browseStack.value[idx]
  browseStack.value = browseStack.value.slice(0, idx + 1)
  browseLoad(crumb ? crumb.url : '')
}

function doBrowseSearch() {
  browseStack.value = []
  browseLoad('', browseQuery.value.trim())
}

function browseNext() {
  if (!browsePage.value?.next) return
  const next = browsePage.value.next
  browseStack.value.push({ title: '下一页', url: next })
  browseLoad(next)
}

function asArray(v) {
  return Array.isArray(v) ? v : []
}

function normalizePublication(pub) {
  return { ...pub, acquisitions: asArray(pub.acquisitions) }
}

function actionKey(pub, acq) {
  return `${pub.source_id}|${pub.id || pub.title}|${acq ? acq.href : 'formats'}`
}

function coverOf(pub) {
  return pub.cover_url ? bookSourceApi.coverUrl(pub.cover_url) : ''
}

function onCoverError(e) {
  e.target.style.display = 'none'
}

function accessLabel(access) {
  return ({
    public: '可公开阅读',
    borrowable: '可借阅',
    printdisabled: '受限',
    no_ebook: '无电子书'
  })[access] || access
}

function openExternal(url) {
  window.open(url, '_blank', 'noopener,noreferrer')
}

async function loadFormats(pub) {
  const key = actionKey(pub)
  formatLoading.value = key
  try {
    const res = await bookSourceApi.formats({ source_id: pub.source_id, pub_id: pub.id })
    pub.acquisitions = asArray(res.data?.acquisitions)
    pub.can_import = pub.acquisitions.length > 0
    if (!pub.can_import) ElMessage.info('该书暂无可直接下载的格式')
  } catch {
    ElMessage.error('获取下载格式失败')
  } finally {
    formatLoading.value = ''
  }
}

async function importPub(pub, acq) {
  const key = actionKey(pub, acq)
  busyKey.value = key
  try {
    await bookSourceApi.importBook({
      source_id: pub.source_id,
      title: pub.title,
      author: pub.author,
      description: pub.summary,
      href: acq.href,
      type: acq.type,
      label: acq.label
    })
    ElMessage.success(`已导入《${pub.title}》，可在书架中阅读`)
  } catch (e) {
    if (e.response?.status === 409) {
      ElMessage.info('这本书已在书架中')
    } else {
      ElMessage.error(e.response?.data?.error || '导入失败')
    }
  } finally {
    busyKey.value = ''
  }
}

function openAdd() {
  editingId.value = null
  form.name = ''
  form.url = ''
  form.username = ''
  form.password = ''
  connectionText.value = ''
  testResult.value = null
  dialogVisible.value = true
}

defineExpose({ openAdd })

function openEdit(s) {
  editingId.value = s.id
  form.name = s.name
  form.url = s.url
  form.username = ''
  form.password = ''
  connectionText.value = ''
  testResult.value = null
  dialogVisible.value = true
}

const connectionPatterns = [
  ['name', /^(?:名称|名字|Name)\s*[:：]\s*(.+)$/i],
  ['url', /^(?:地址|网址|链接|URL)\s*[:：]\s*(.+)$/i],
  ['username', /^(?:用户名|账号|Username)\s*[:：]\s*(.+)$/i],
  ['password', /^(?:密码|Password)\s*[:：]\s*(.+)$/i]
]

function parseConnectionText(text) {
  const out = {}
  for (const line of String(text || '').split(/\r?\n/)) {
    const s = line.trim()
    if (!s) continue
    for (const [key, re] of connectionPatterns) {
      const m = s.match(re)
      if (m) {
        out[key] = m[1].trim()
        break
      }
    }
  }
  if (!out.url) {
    const m = String(text || '').match(/https?:\/\/[^\s，,；;]+/)
    if (m) out.url = m[0]
  }
  return out
}

function onConnectionInput(text) {
  const parsed = parseConnectionText(text)
  if (parsed.name) form.name = parsed.name
  if (parsed.url) form.url = parsed.url
  if (parsed.username) form.username = parsed.username
  if (parsed.password) form.password = parsed.password
  testResult.value = null
}

async function testConnection() {
  if (!form.url.trim()) {
    ElMessage.info('请先填写 OPDS 地址')
    return
  }
  testing.value = true
  testResult.value = null
  try {
    const payload = { url: form.url.trim(), username: form.username, password: form.password }
    if (editingId.value) payload.id = editingId.value
    const res = await bookSourceApi.test(payload)
    testResult.value = res.data
  } catch (e) {
    testResult.value = { ok: false, error: e.response?.data?.error || '无法连接书源' }
  } finally {
    testing.value = false
  }
}

async function saveSource() {
  if (!form.url.trim()) {
    ElMessage.info('请填写 OPDS 地址')
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.name.trim(),
      url: form.url.trim(),
      username: form.username.trim(),
      password: form.password
    }
    if (editingId.value) {
      await bookSourceApi.update(editingId.value, payload)
      ElMessage.success('书源已更新')
    } else {
      await bookSourceApi.create(payload)
      ElMessage.success('书源已添加')
    }
    dialogVisible.value = false
    await loadSources()
    if (findMode.value === 'browse') browseRoot()
  } catch (e) {
    ElMessage.error(e.response?.data?.error || '保存失败')
  } finally {
    saving.value = false
  }
}

async function removeSource(s) {
  try {
    await ElMessageBox.confirm(`确定删除书源「${s.name}」吗？已导入的图书不受影响。`, '删除书源', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消'
    })
    await bookSourceApi.remove(s.id)
    ElMessage.success('已删除')
    delete selectedScopes[s.key]
    delete enabledMap[s.key]
    await loadSources()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error('删除失败')
  }
}

onMounted(loadSources)
</script>

<style scoped>
.sources-page {
  max-width: 1400px;
  margin: 0 auto;
  padding: 0 0 40px;
}

.sources-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 18px;
  gap: 12px;
}

.sources-nav {
  display: flex;
  gap: 6px;
  background: var(--el-fill-color-light);
  padding: 4px;
  border-radius: 12px;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 8px 18px;
  border-radius: 9px;
  cursor: pointer;
  font-size: 14px;
  font-weight: 500;
  color: var(--el-text-color-regular);
  transition: all 0.2s;
}

.nav-item.active {
  background: #fff;
  color: var(--el-color-primary);
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.06);
}

.hero,
.manage-block,
.result-group,
.browse-panel {
  background: var(--el-bg-color);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 14px;
  padding: 20px 22px;
  margin-bottom: 16px;
}

.hero-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 8px;
}

.hero-title {
  font-size: 20px;
  font-weight: 700;
}

.sub-nav {
  display: flex;
  gap: 2px;
  background: var(--el-fill-color-light);
  padding: 3px;
  border-radius: 9px;
}

.sub-nav-item {
  border: 0;
  background: transparent;
  padding: 5px 13px;
  border-radius: 6px;
  cursor: pointer;
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  transition: all 0.2s;
}

.sub-nav-item:hover {
  color: var(--el-text-color-primary);
}

.sub-nav-item.active {
  background: var(--el-bg-color);
  color: var(--el-color-primary);
  box-shadow: 0 1px 5px rgba(15, 23, 42, 0.06);
}

.hero-desc {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  line-height: 1.6;
  margin-bottom: 18px;
}

.find-controls {
  display: flex;
}
/* 搜索按钮与输入框贴合，使用主题渐变，避免独立浮起圆角块 */
.find-controls :deep(.el-input__wrapper) {
  border-radius: 12px 0 0 12px;
}
.find-controls :deep(.el-input-group__append) {
  padding: 0 22px;
  border-radius: 0 12px 12px 0;
  border: none;
  box-shadow: none;
  background-color: var(--app-primary);
  background-image: var(--app-gradient);
}
.find-controls :deep(.el-input-group__append button.el-button) {
  color: #fff;
  font-weight: 600;
}
.find-controls :deep(.el-input-group__append button.el-button:hover) {
  color: #fff;
  opacity: 0.92;
}

.scope-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 12px;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.scope-label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  flex-shrink: 0;
}

.scope-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 2px 18px;
  flex: 1;
}

.scope-chip {
  margin: 0 !important;
  height: 28px;
  font-size: 13px;
  color: var(--el-text-color-regular);
}

.scope-chip :deep(.el-checkbox__inner) {
  width: 14px;
  height: 14px;
  border-radius: 3px;
}

.scope-chip :deep(.el-checkbox__label) {
  padding-left: 6px;
  font-size: 13px;
}

.scope-manage {
  flex-shrink: 0;
}

.mine-tag {
  font-style: normal;
  font-size: 11px;
  margin-left: 4px;
  color: var(--el-color-warning);
}

.browse-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px dashed var(--el-border-color-lighter);
}

.breadcrumbs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px;
  font-size: 13px;
}

.crumb-sep {
  color: var(--el-text-color-placeholder);
}

.group-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
}

.group-name {
  font-size: 16px;
  font-weight: 600;
}

.group-count {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.group-error {
  font-size: 12px;
  color: var(--el-color-danger);
}

.group-empty {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.pub-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(330px, 1fr));
  gap: 14px;
}

.pub-card {
  display: flex;
  gap: 12px;
  padding: 12px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 10px;
  background: var(--el-fill-color-blank);
}

.pub-cover {
  width: 68px;
  height: 96px;
  flex-shrink: 0;
  border-radius: 6px;
  overflow: hidden;
  background: var(--el-fill-color-light);
}

.pub-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.cover-fallback {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 24px;
  font-weight: 700;
  color: #fff;
  background: linear-gradient(135deg, #6cb8ff, #3569d6);
}

.pub-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.pub-title {
  font-size: 14px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pub-author {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pub-summary {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.pub-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.pub-actions {
  margin-top: auto;
  padding-top: 6px;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.nav-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 10px;
  margin-bottom: 16px;
}

.nav-card {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 11px 13px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 9px;
  cursor: pointer;
  font-size: 14px;
  transition: all 0.15s;
}

.nav-card:hover {
  border-color: var(--el-color-primary-light-5);
  background: var(--el-color-primary-light-9);
}

.nav-card span {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nav-arrow {
  color: var(--el-text-color-placeholder);
}

.next-page {
  display: flex;
  justify-content: center;
  margin-top: 18px;
}

.empty-tip {
  padding: 36px 0;
  text-align: center;
  color: var(--el-text-color-secondary);
  font-size: 14px;
}

.empty-tip.error {
  color: var(--el-color-danger);
}

.block-title {
  font-size: 16px;
  font-weight: 600;
  margin-bottom: 4px;
}

.block-desc {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  line-height: 1.6;
  margin-bottom: 14px;
}

.source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 0;
  border-top: 1px solid var(--el-border-color-lighter);
}

.source-info {
  min-width: 0;
  flex: 1;
}

.source-name {
  font-size: 14px;
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 8px;
}

.source-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 3px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.source-ops {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.paste-box {
  margin-bottom: 14px;
}

.test-result {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.test-result em {
  font-style: normal;
}

@media (max-width: 768px) {
  .hero-head {
    align-items: flex-start;
  }

  /* 搜索范围：标题与「管理书源」同一行，复选框在下方多列流式排列 */
  .scope-row {
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    gap: 10px 12px;
  }
  .scope-label {
    grid-column: 1;
    grid-row: 1;
  }
  .scope-manage {
    grid-column: 2;
    grid-row: 1;
    margin-left: 0;
  }
  .scope-chips {
    grid-column: 1 / -1;
    flex: none;
    width: 100%;
    gap: 6px 16px;
  }
  .scope-chip {
    height: 26px;
  }

  .pub-grid,
  .nav-list {
    grid-template-columns: 1fr;
  }

  .source-ops {
    gap: 4px;
  }
}
</style>
