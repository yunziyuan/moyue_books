<template>
  <div class="lib-hub">
    <!-- tab 条 + 右侧操作区（参考设置页分段式导航） -->
    <div class="hub-bar">
      <nav class="hub-nav">
        <div
          class="nav-item"
          :class="{ active: activeTab === 'library' }"
          @click="switchTab('library')"
        >
          <el-icon :size="18"><Collection /></el-icon>
          <span>媒体库</span>
        </div>
        <div
          class="nav-item"
          :class="{ active: activeTab === 'import' }"
          @click="switchTab('import')"
        >
          <el-icon :size="18"><UploadFilled /></el-icon>
          <span>导入图书</span>
        </div>
        <div
          class="nav-item"
          :class="{ active: activeTab === 'find' }"
          @click="switchTab('find')"
        >
          <el-icon :size="18"><Search /></el-icon>
          <span>找书</span>
        </div>
        <div
          class="nav-item"
          :class="{ active: activeTab === 'manage' }"
          @click="switchTab('manage')"
        >
          <el-icon :size="18"><Connection /></el-icon>
          <span>书源管理</span>
        </div>
      </nav>

      <div class="hub-actions">
        <!-- 媒体库：新建按钮 -->
        <el-button
          v-if="activeTab === 'library'"
          type="primary"
          @click="libRef && libRef.openCreate()"
        >
          <el-icon><Plus /></el-icon> 新建媒体库
        </el-button>
        <!-- 导入图书：搜索最近导入 -->
        <el-input
          v-else-if="activeTab === 'import'"
          v-model="importQuery"
          placeholder="搜索最近导入..."
          clearable
          class="hub-search"
        >
          <template #prefix>
            <el-icon><Search /></el-icon>
          </template>
        </el-input>
        <!-- 书源管理：添加书源 -->
        <el-button
          v-else-if="activeTab === 'manage'"
          type="primary"
          @click="sourcesRef && sourcesRef.openAdd()"
        >
          <el-icon><Plus /></el-icon> 添加书源
        </el-button>
      </div>
    </div>

    <div class="hub-content">
      <LibraryList v-show="activeTab === 'library'" ref="libRef" />
      <Upload v-show="activeTab === 'import'" :recent-query="importQuery" />
      <BookSources
        v-show="activeTab === 'find' || activeTab === 'manage'"
        ref="sourcesRef"
        :embedded="true"
        :tab="activeTab"
        @update:tab="switchTab"
      />
    </div>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import LibraryList from '@/views/LibraryList.vue'
import Upload from '@/views/Upload.vue'
import BookSources from '@/views/BookSources.vue'

const route = useRoute()
const router = useRouter()
const TABS = ['library', 'import', 'find', 'manage']
const tabFromRoute = () => (TABS.includes(route.query.tab) ? route.query.tab : 'find')
// 菜单已更名为「书源」，默认展示「找书」；支持 ?tab=library / import / find / manage 深链
const activeTab = ref(tabFromRoute())
const importQuery = ref('')

const libRef = ref(null)
const sourcesRef = ref(null)

const switchTab = (key) => {
  if (!TABS.includes(key)) return
  activeTab.value = key
  if (route.query.tab !== key) {
    router.replace({ path: '/libraries', query: { tab: key } })
  }
}

watch(
  () => route.query.tab,
  () => {
    activeTab.value = tabFromRoute()
  }
)
</script>

<style scoped>
.lib-hub {
  position: relative;
  max-width: 1400px;
  margin: 0 auto;
  padding: 0 0 40px;
}

/* 分段式 tab 条（与设置页 .settings-nav 一致） */
.hub-bar {
  position: relative;
  z-index: 1;
  display: flex;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 22px;
  align-items: stretch;
  padding: 8px;
  border-radius: 18px;
  background: rgba(255, 255, 255, 0.8);
  border: 1px solid rgba(255, 255, 255, 0.75);
  box-shadow: 0 8px 28px rgba(31, 38, 135, 0.08);
}

.hub-nav {
  display: flex;
  align-items: stretch;
  gap: 8px;
  padding: 8px;
}
.nav-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
  border-radius: 12px;
  cursor: pointer;
  color: #475569;
  font-weight: 600;
  font-size: 15px;
  transition: all 0.2s;
  user-select: none;
  white-space: nowrap;
}
.nav-item:hover {
  background: color-mix(in srgb, var(--app-primary) 6%, transparent);
  color: var(--app-primary);
}
.nav-item.active {
  background: linear-gradient(135deg, var(--app-primary), color-mix(in srgb, var(--app-primary) 55%, #8b5cf6));
  color: #fff;
  box-shadow: 0 8px 20px color-mix(in srgb, var(--app-primary) 35%, transparent);
}

.hub-actions {
  display: flex;
  align-items: center;
  margin-right: 10px;
}
.hub-search {
  width: 240px;
}

.hub-content {
  position: relative;
  z-index: 1;
}

/* ========== 顶部操作区：输入框 / 按钮与主题色一致 ==========
   仅作用于 .hub-bar，避免污染子页面（书源页的 append/link 按钮等） */
.lib-hub .hub-bar :deep(.el-input),
.lib-hub .hub-bar :deep(.el-select) {
  --el-color-primary: var(--app-primary);
}

/* 输入框 / 选择框：圆角玻璃质感 + 主题色聚焦描边 */
.lib-hub .hub-bar :deep(.el-input__wrapper),
.lib-hub .hub-bar :deep(.el-select__wrapper) {
  background: rgba(255, 255, 255, 0.9);
  border-radius: 12px;
  box-shadow: 0 0 0 1px rgba(148, 163, 184, 0.4) inset;
  transition: box-shadow 0.2s, background 0.2s;
}
.lib-hub .hub-bar :deep(.el-input__wrapper:hover),
.lib-hub .hub-bar :deep(.el-select__wrapper:hover) {
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--app-primary) 60%, transparent) inset;
}
.lib-hub .hub-bar :deep(.el-input__wrapper.is-focus),
.lib-hub .hub-bar :deep(.el-select__wrapper.is-focused) {
  box-shadow: 0 0 0 1px var(--app-primary) inset, 0 4px 14px rgba(31, 38, 135, 0.1);
}

/* 主按钮：使用主题渐变（与 tab 高亮一致），去除默认蓝色 */
.lib-hub .hub-bar :deep(.el-button--primary) {
  background: var(--app-gradient, linear-gradient(135deg, #6366f1, #8b5cf6));
  border: none;
  border-radius: 10px;
  box-shadow: 0 8px 20px color-mix(in srgb, var(--app-primary) 32%, transparent);
  transition: filter 0.2s, transform 0.1s;
}
.lib-hub .hub-bar :deep(.el-button--primary:hover) {
  background: var(--app-gradient, linear-gradient(135deg, #6366f1, #8b5cf6));
  filter: brightness(1.06);
}
.lib-hub .hub-bar :deep(.el-button--primary:active) {
  filter: brightness(0.96);
}
.lib-hub .hub-bar :deep(.el-button--primary.is-disabled) {
  background: var(--app-gradient, linear-gradient(135deg, #6366f1, #8b5cf6));
  opacity: 0.5;
  box-shadow: none;
}

/* 移动端 */
@media (max-width: 768px) {
  .hub-bar {
    flex-direction: column;
    align-items: stretch;
    gap: 10px;
    padding: 8px;
  }
  /* tab 等分铺满一行，隐藏图标以容纳 4 个标签，避免横向裁切 */
  .hub-nav {
    width: 100%;
    min-width: 0;
    overflow: visible;
    padding: 2px;
    gap: 4px;
  }
  .nav-item {
    flex: 1 1 0;
    min-width: 0;
    justify-content: center;
    padding: 10px 4px;
    font-size: 13px;
    gap: 0;
  }
  .nav-item .el-icon {
    display: none;
  }
  /* 操作区（按钮 / 搜索框）满宽且高度一致，整齐排布 */
  .hub-actions {
    width: 100%;
    margin-right: 0;
  }
  .hub-actions :deep(.el-button) {
    width: 100%;
    height: 40px;
    border-radius: 10px;
  }
  .hub-search {
    width: 100%;
  }
  .hub-search :deep(.el-input__wrapper) {
    height: 40px;
  }
}
</style>
