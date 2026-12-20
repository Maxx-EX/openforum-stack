# 多语言

界面文案目前内联在组件中（中文为主）。新增语言时在此目录放 `xx.ts`：

```ts
export default { nav: { home: "Home" }, ... }
```

路由 `meta.title` 与 `stores/ui` 的 toast 文案通过同一 key 表查找；
`site.locale` 决定默认语言，用户可在设置里覆盖。
