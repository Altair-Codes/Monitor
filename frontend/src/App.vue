<template>
  <el-config-provider :locale="zhCn">
    <div class="app-layout">
      <router-view />
    </div>
  </el-config-provider>
</template>

<script setup lang="ts">
import { ElConfigProvider } from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
</script>

<style>
* {
  box-sizing: border-box;
  margin: 0;
  padding: 0;
}
body {
  font-family: var(--font-sans);
  background-color: var(--bg-canvas);
  color: var(--ink-primary);
  -webkit-font-smoothing: antialiased;
}
.app-layout {
  min-height: 100vh;
}
</style>
