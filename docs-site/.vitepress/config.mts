import { defineConfig } from "vitepress";

const enSidebar = [
  {
    text: "Getting Started",
    items: [
      { text: "What is AeroTest", link: "/guide/why-aerotest" },
      { text: "30-Second Quick Start", link: "/guide/getting-started" },
    ],
  },
  {
    text: "1. Device Coverage & Remote Control",
    items: [
      { text: "Connect Devices (Android / iOS / HarmonyOS)", link: "/guide/devices" },
      { text: "Deep Diagnostics Lab", link: "/guide/diagnostics-lab" },
    ],
  },
  {
    text: "2. AI-Native Workbench",
    items: [
      { text: "AI Omni-Workbench", link: "/guide/agent-workbench" },
    ],
  },
  {
    text: "3. Open Plugin & Skill Ecosystem",
    items: [
      { text: "Plugins SDK & Seamless System Embedding", link: "/guide/plugins-and-harness" },
      { text: "CLI, MCP & Dual-Habitat Skills", link: "/guide/mcp-server" },
    ],
  },
  {
    text: "4. Test Engineering & Delivery",
    items: [
      { text: "4-Stage Studio, Matrix & CI Gate", link: "/guide/automation-ai" },
    ],
  },
  {
    text: "Craft & Highlights",
    items: [
      { text: "11 Craft Highlights", link: "/guide/highlights" },
    ],
  },
  {
    text: "Troubleshooting",
    items: [
      { text: "Overview & aerotest doctor", link: "/guide/troubleshooting" },
      { text: "Android & OEM ROMs", link: "/guide/troubleshooting-android" },
      { text: "iOS & WDA", link: "/guide/troubleshooting-ios" },
      { text: "HarmonyOS NEXT", link: "/guide/troubleshooting-harmony" },
      { text: "Streaming & Reverse Proxy", link: "/guide/troubleshooting-stream" },
      { text: "Automation, UI Tree & AI", link: "/guide/troubleshooting-automation" },
      { text: "FAQ", link: "/guide/faq" },
    ],
  },
  {
    text: "Editions & Security",
    items: [
      { text: "Editions & Enterprise HA", link: "/guide/enterprise-ha" },
      { text: "Financial App Testing", link: "/guide/financial-security" },
      { text: "Device Lab Hardware BOM", link: "/guide/hardware-lab-bom" },
    ],
  },
  {
    text: "Reference",
    items: [
      { text: "Architecture Overview", link: "/guide/architecture" },
      { text: "API, CLI & Wire Protocol", link: "/reference/api-protocol" },
      { text: "Changelog", link: "/guide/changelog" },
    ],
  },
];

const zhSidebar = [
  {
    text: "快速入门",
    items: [
      { text: "什么是 AeroTest", link: "/zh/guide/why-aerotest" },
      { text: "30 秒快速上手", link: "/zh/guide/getting-started" },
    ],
  },
  {
    text: "1. 设备覆盖与实时远控",
    items: [
      { text: "接入移动真机（Android / iOS / 鸿蒙）", link: "/zh/guide/devices" },
      { text: "深度诊断实验室", link: "/zh/guide/diagnostics-lab" },
    ],
  },
  {
    text: "2. AI 原生工作台",
    items: [
      { text: "AI 全域总控台", link: "/zh/guide/agent-workbench" },
    ],
  },
  {
    text: "3. 开放插件与技能生态",
    items: [
      { text: "插件 SDK 与系统无缝嵌入", link: "/zh/guide/plugins-and-harness" },
      { text: "CLI、MCP 与双栖 Skill", link: "/zh/guide/mcp-server" },
    ],
  },
  {
    text: "4. 测试工程化能力",
    items: [
      { text: "四阶测试工程中心、矩阵与 CI", link: "/zh/guide/automation-ai" },
    ],
  },
  {
    text: "细节与亮点合集",
    items: [
      { text: "11 大细节与亮点", link: "/zh/guide/highlights" },
    ],
  },
  {
    text: "排障中心",
    items: [
      { text: "排障总览与 aerotest doctor", link: "/zh/guide/troubleshooting" },
      { text: "Android 与国产 ROM 排障", link: "/zh/guide/troubleshooting-android" },
      { text: "iOS 真机与 WDA 排障", link: "/zh/guide/troubleshooting-ios" },
      { text: "HarmonyOS NEXT 排障", link: "/zh/guide/troubleshooting-harmony" },
      { text: "投屏黑屏、卡顿与反代", link: "/zh/guide/troubleshooting-stream" },
      { text: "自动化、控件树与 AI 排障", link: "/zh/guide/troubleshooting-automation" },
      { text: "高频常见问题 FAQ", link: "/zh/guide/faq" },
    ],
  },
  {
    text: "版本体系与安全",
    items: [
      { text: "版本体系与企业高可用", link: "/zh/guide/enterprise-ha" },
      { text: "金融与高安全测试", link: "/zh/guide/financial-security" },
      { text: "真机机柜 BOM 指南", link: "/zh/guide/hardware-lab-bom" },
    ],
  },
  {
    text: "技术参考",
    items: [
      { text: "架构概览", link: "/zh/guide/architecture" },
      { text: "API、CLI 与通信协议", link: "/zh/reference/api-protocol" },
      { text: "更新日志", link: "/zh/guide/changelog" },
    ],
  },
];

export default defineConfig({
  base: "/aerotest/",
  cleanUrls: true,
  lastUpdated: true,
  head: [
    ["link", { rel: "icon", type: "image/svg+xml", href: "/aerotest/favicon.svg" }],
    ["link", { rel: "apple-touch-icon", href: "/aerotest/logo.png" }],
    ["meta", { name: "theme-color", content: "#2563eb" }],
    ["meta", { name: "og:type", content: "website" }],
    ["meta", { name: "og:site_name", content: "AeroTest" }],
  ],
  themeConfig: {
    logo: "/logo.svg",
    search: {
      provider: "local",
      options: {
        locales: {
          zh: {
            translations: {
              button: {
                buttonText: "搜索文档",
                buttonAriaLabel: "搜索文档",
              },
              modal: {
                noResultsText: "无法找到相关结果",
                resetButtonTitle: "清除查询条件",
                footer: {
                  selectText: "选择",
                  navigateText: "切换",
                  closeText: "关闭",
                },
              },
            },
          },
        },
      },
    },
    socialLinks: [
      { icon: "github", link: "https://github.com/yingshuaichen/aerotest" },
    ],
  },
  locales: {
    root: {
      label: "English",
      lang: "en-US",
      title: "AeroTest",
      description:
        "AI-Native Real-Device Cloud Testing & Diagnostics Platform for Android, iOS & HarmonyOS NEXT",
      themeConfig: {
        editLink: {
          pattern:
            "https://github.com/yingshuaichen/aerotest/edit/main/docs-site/:path",
          text: "Edit this page on GitHub",
        },
        nav: [
          { text: "Home", link: "/" },
          { text: "What is AeroTest", link: "/guide/why-aerotest" },
          { text: "Highlights", link: "/guide/highlights" },
          { text: "Quick Start", link: "/guide/getting-started" },
          {
            text: "Features",
            items: [
              {
                text: "1. Device Coverage & Remote Control",
                items: [
                  { text: "Connect Devices (Android / iOS / HarmonyOS)", link: "/guide/devices" },
                  { text: "Deep Diagnostics Lab", link: "/guide/diagnostics-lab" },
                ],
              },
              {
                text: "2. AI-Native Workbench",
                items: [
                  { text: "AI Omni-Workbench", link: "/guide/agent-workbench" },
                ],
              },
              {
                text: "3. Open Plugin & Skill Ecosystem",
                items: [
                  { text: "Plugins SDK & Seamless System Embedding", link: "/guide/plugins-and-harness" },
                  { text: "CLI, MCP & Dual-Habitat Skills", link: "/guide/mcp-server" },
                ],
              },
              {
                text: "4. Test Engineering & Delivery",
                items: [
                  { text: "4-Stage Studio, Matrix & CI Gate", link: "/guide/automation-ai" },
                ],
              },
            ],
          },
          {
            text: "Troubleshooting",
            items: [
              { text: "Overview & aerotest doctor", link: "/guide/troubleshooting" },
              { text: "Android & OEM ROMs", link: "/guide/troubleshooting-android" },
              { text: "iOS & WDA", link: "/guide/troubleshooting-ios" },
              { text: "HarmonyOS NEXT", link: "/guide/troubleshooting-harmony" },
              { text: "Streaming & Reverse Proxy", link: "/guide/troubleshooting-stream" },
              { text: "Automation, UI Tree & AI", link: "/guide/troubleshooting-automation" },
              { text: "FAQ", link: "/guide/faq" },
            ],
          },
          {
            text: "Editions",
            items: [
              { text: "Personal / Team / Enterprise", link: "/guide/enterprise-ha" },
              { text: "Financial & High-Security Apps", link: "/guide/financial-security" },
              { text: "Device Lab Hardware BOM", link: "/guide/hardware-lab-bom" },
            ],
          },
          { text: "API", link: "/reference/api-protocol" },
          {
            text: "v1.2.1",
            items: [
              {
                text: "Changelog (v1.2.1)",
                link: "/guide/changelog",
              },
              {
                text: "Download v1.2.1 Releases",
                link: "https://github.com/yingshuaichen/aerotest/releases",
              },
              {
                text: "Open Ecosystem (SDK & Skills)",
                link: "https://github.com/yingshuaichen/aerotest",
              },
              {
                text: "MIT Ecosystem License",
                link: "https://github.com/yingshuaichen/aerotest/blob/main/LICENSE",
              },
            ],
          },
        ],
        sidebar: {
          "/guide/": enSidebar,
          "/reference/": enSidebar,
        },
        outline: {
          label: "On this page",
          level: [2, 3],
        },
        footer: {
          message: "Core-Closed, Ecosystem-Open (MIT) · AeroTest v1.2.1",
          copyright: "Copyright © 2026 AeroTest Contributors",
        },
      },
    },
    zh: {
      label: "简体中文",
      lang: "zh-CN",
      link: "/zh/",
      title: "AeroTest",
      description:
        "新一代 AI 原生移动真机测试与诊断平台，统一支持 Android、iOS 与 HarmonyOS NEXT",
      themeConfig: {
        editLink: {
          pattern:
            "https://github.com/yingshuaichen/aerotest/edit/main/docs-site/:path",
          text: "在 GitHub 上编辑此页",
        },
        nav: [
          { text: "首页", link: "/zh/" },
          { text: "什么是 AeroTest", link: "/zh/guide/why-aerotest" },
          { text: "亮点合集", link: "/zh/guide/highlights" },
          { text: "快速上手", link: "/zh/guide/getting-started" },
          {
            text: "核心功能",
            items: [
              {
                text: "1. 设备覆盖与实时远控",
                items: [
                  { text: "接入移动真机（Android / iOS / 鸿蒙）", link: "/zh/guide/devices" },
                  { text: "深度诊断实验室", link: "/zh/guide/diagnostics-lab" },
                ],
              },
              {
                text: "2. AI 原生工作台",
                items: [
                  { text: "AI 全域总控台", link: "/zh/guide/agent-workbench" },
                ],
              },
              {
                text: "3. 开放插件与技能生态",
                items: [
                  { text: "插件 SDK 与系统无缝嵌入", link: "/zh/guide/plugins-and-harness" },
                  { text: "CLI、MCP 与双栖 Skill", link: "/zh/guide/mcp-server" },
                ],
              },
              {
                text: "4. 测试工程化能力",
                items: [
                  { text: "四阶测试工程中心、矩阵与 CI", link: "/zh/guide/automation-ai" },
                ],
              },
            ],
          },
          {
            text: "排障中心",
            items: [
              { text: "排障总览与 aerotest doctor", link: "/zh/guide/troubleshooting" },
              { text: "Android 与国产 ROM 排障", link: "/zh/guide/troubleshooting-android" },
              { text: "iOS 真机与 WDA 排障", link: "/zh/guide/troubleshooting-ios" },
              { text: "HarmonyOS NEXT 排障", link: "/zh/guide/troubleshooting-harmony" },
              { text: "投屏黑屏、卡顿与反代", link: "/zh/guide/troubleshooting-stream" },
              { text: "自动化、控件树与 AI 排障", link: "/zh/guide/troubleshooting-automation" },
              { text: "高频常见问题 FAQ", link: "/zh/guide/faq" },
            ],
          },
          {
            text: "版本与安全",
            items: [
              { text: "Personal / Team / Enterprise", link: "/zh/guide/enterprise-ha" },
              { text: "金融与高安全实践", link: "/zh/guide/financial-security" },
              { text: "真机机柜 BOM 指南", link: "/zh/guide/hardware-lab-bom" },
            ],
          },
          { text: "API 参考", link: "/zh/reference/api-protocol" },
          {
            text: "v1.2.1",
            items: [
              {
                text: "更新日志（v1.2.1）",
                link: "/zh/guide/changelog",
              },
              {
                text: "下载 v1.2.1 正式版",
                link: "https://github.com/yingshuaichen/aerotest/releases",
              },
              {
                text: "开放生态仓（SDK 与 Skills）",
                link: "https://github.com/yingshuaichen/aerotest",
              },
              {
                text: "MIT 生态开源协议",
                link: "https://github.com/yingshuaichen/aerotest/blob/main/LICENSE",
              },
            ],
          },
        ],
        sidebar: {
          "/zh/guide/": zhSidebar,
          "/zh/reference/": zhSidebar,
        },
        outline: {
          label: "本页目录",
          level: [2, 3],
        },
        docFooter: {
          prev: "上一篇",
          next: "下一篇",
        },
        lastUpdated: {
          text: "最后更新于",
        },
        footer: {
          message: "Core-Closed, Ecosystem-Open（MIT 开放生态）· AeroTest v1.2.1",
          copyright: "Copyright © 2026 AeroTest Contributors",
        },
      },
    },
  },
});
