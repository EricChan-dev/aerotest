import { defineConfig } from "vitepress";

export default defineConfig({
  base: "/aerotest/",
  cleanUrls: true,
  lastUpdated: true,
  head: [
    ["meta", { name: "theme-color", content: "#2563eb" }],
    ["meta", { name: "og:type", content: "website" }],
    ["meta", { name: "og:site_name", content: "AeroTest" }],
  ],
  themeConfig: {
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
        "AI-Native Real-Device Cloud Testing & Diagnostics Platform for Android, iOS (15–26) & HarmonyOS NEXT",
      themeConfig: {
        editLink: {
          pattern:
            "https://github.com/yingshuaichen/aerotest/edit/main/docs-site/:path",
          text: "Edit this page on GitHub",
        },
        nav: [
          { text: "Home", link: "/" },
          { text: "What is AeroTest", link: "/guide/why-aerotest" },
          { text: "Quick Start", link: "/guide/getting-started" },
          {
            text: "Features",
            items: [
              { text: "AI Omni-Workbench", link: "/guide/agent-workbench" },
              { text: "Device Setup (Android / iOS / HarmonyOS)", link: "/guide/devices" },
              { text: "Diagnostics Lab", link: "/guide/diagnostics-lab" },
              { text: "CLI, MCP & Skills", link: "/guide/mcp-server" },
              { text: "Plugins SDK & Dual-Mode Embed", link: "/guide/plugins-and-harness" },
              { text: "4-Stage Studio, Matrix & CI", link: "/guide/automation-ai" },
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
            text: "v1.0.0",
            items: [
              {
                text: "Download v1.0.0 Releases",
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
        sidebar: [
          {
            text: "Getting Started",
            items: [
              { text: "What is AeroTest", link: "/guide/why-aerotest" },
              { text: "30-Second Quick Start", link: "/guide/getting-started" },
              { text: "Connect Devices", link: "/guide/devices" },
            ],
          },
          {
            text: "Core Features",
            items: [
              { text: "AI Omni-Workbench", link: "/guide/agent-workbench" },
              { text: "Diagnostics Lab", link: "/guide/diagnostics-lab" },
              { text: "CLI, MCP & Skills", link: "/guide/mcp-server" },
              { text: "4-Stage Studio, Matrix & CI", link: "/guide/automation-ai" },
              { text: "Plugins SDK & Dual-Mode Embed", link: "/guide/plugins-and-harness" },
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
            ],
          },
        ],
        outline: {
          label: "On this page",
          level: [2, 3],
        },
        footer: {
          message: "Core-Closed, Ecosystem-Open (MIT) · AeroTest v1.0.0",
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
        "新一代 AI 原生三端真机测试与诊断平台，统一支持 Android、iOS (15–26) 与 HarmonyOS NEXT",
      themeConfig: {
        editLink: {
          pattern:
            "https://github.com/yingshuaichen/aerotest/edit/main/docs-site/:path",
          text: "在 GitHub 上编辑此页",
        },
        nav: [
          { text: "首页", link: "/zh/" },
          { text: "什么是 AeroTest", link: "/zh/guide/why-aerotest" },
          { text: "快速上手", link: "/zh/guide/getting-started" },
          {
            text: "核心功能",
            items: [
              { text: "AI 全域总控台", link: "/zh/guide/agent-workbench" },
              { text: "三端真机接入", link: "/zh/guide/devices" },
              { text: "深度诊断实验室", link: "/zh/guide/diagnostics-lab" },
              { text: "CLI、MCP 与 Skill", link: "/zh/guide/mcp-server" },
              { text: "插件 SDK 与双模嵌入", link: "/zh/guide/plugins-and-harness" },
              { text: "四阶工程中心、矩阵与 CI", link: "/zh/guide/automation-ai" },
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
            text: "v1.0.0",
            items: [
              {
                text: "下载 v1.0.0 正式版",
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
        sidebar: [
          {
            text: "快速入门",
            items: [
              { text: "什么是 AeroTest", link: "/zh/guide/why-aerotest" },
              { text: "30 秒快速上手", link: "/zh/guide/getting-started" },
              { text: "接入三端真机", link: "/zh/guide/devices" },
            ],
          },
          {
            text: "核心功能",
            items: [
              { text: "AI 全域总控台", link: "/zh/guide/agent-workbench" },
              { text: "深度诊断实验室", link: "/zh/guide/diagnostics-lab" },
              { text: "CLI、MCP 与 Skill", link: "/zh/guide/mcp-server" },
              { text: "四阶工程中心、矩阵与 CI", link: "/zh/guide/automation-ai" },
              { text: "插件 SDK 与双模嵌入", link: "/zh/guide/plugins-and-harness" },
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
            ],
          },
        ],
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
          message: "Core-Closed, Ecosystem-Open（MIT 开放生态）· AeroTest v1.0.0",
          copyright: "Copyright © 2026 AeroTest Contributors",
        },
      },
    },
  },
});
