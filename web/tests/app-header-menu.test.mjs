import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))
const source = readFileSync(resolve(here, '../src/components/AppHeader.vue'), 'utf8')
const menu = source.match(/<el-dropdown-menu>([\s\S]*?)<\/el-dropdown-menu>/)?.[1] ?? ''
const menuItems = [...menu.matchAll(/<el-dropdown-item\b([^>]*)>([\s\S]*?)<\/el-dropdown-item>/g)]

test('账户菜单只保留退出登录一项', () => {
  assert.equal(menuItems.length, 1)
  assert.match(menuItems[0][1], /command="logout"/)
  assert.match(menuItems[0][2], /退出登录/)
  assert.doesNotMatch(menu, /版本|当前角色|刷新数据|command="refresh"/)
})

test('退出登录不弹二次确认，所有角色共用同一菜单', () => {
  assert.doesNotMatch(source, /ElMessageBox|confirm\(/)
  assert.doesNotMatch(menu, /v-if=|v-show=/)
})
