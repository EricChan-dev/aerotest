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
          root: {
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
      { icon: "github", link: "https://github.com/EricChan-dev/aerotest" },
    ],
  },
  locales: {
    root: {
      label: "简体中文",
      lang: "zh-CN",
      title: "AeroTest",
      description:
        "单文件零依赖的 Android · iOS · HarmonyOS NEXT 物理真机共享、原生 AI MCP Server 与企业级安全自动化平台",
      themeConfig: {
        nav: [
          { text: "首页", link: "/" },
          { text: "为什么选 AeroTest", link: "/guide/why-aerotest" },
          { text: "快速上手", link: "/guide/getting-started" },
          { text: "AI 工作台", link: "/guide/agent-workbench" },
          { text: "原生 MCP", link: "/guide/mcp-server" },
          {
            text: "企业实战方案",
            items: [
              {
                text: "千元级真机实验室 BOM 与防鼓包指南",
                link: "/guide/hardware-lab-bom",
              },
              {
                text: "金融高安全 App (FLAG_SECURE / 盲水印 / 内网合规)",
                link: "/guide/financial-security",
              },
              {
                text: "PostgreSQL + Redis 多副本高可用运维",
                link: "/guide/enterprise-ha",
              },
            ],
          },
          { text: "API 与协议", link: "/reference/api-protocol" },
          {
            text: "v0.3.0",
            items: [
              {
                text: "GitHub Releases",
                link: "https://github.com/EricChan-dev/aerotest/releases",
              },
              {
                text: "GHCR 容器镜像",
                link: "https://github.com/EricChan-dev/aerotest/pkgs/container/aerotest",
              },
            ],
          },
        ],
        sidebar: [
          {
            text: "架构定位与快速开始",
            items: [
              {
                text: "为什么选择 AeroTest？(架构代差)",
                link: "/guide/why-aerotest",
              },
              { text: "快速上手 (4 种部署模式)", link: "/guide/getting-started" },
              { text: "零 CGO 架构与全栈兼容", link: "/guide/architecture" },
              { text: "三端真机接入 (Android/iOS/鸿蒙)", link: "/guide/devices" },
            ],
          },
          {
            text: "AI Agent 与测试工程",
            items: [
              {
                text: "AI Agent Workbench 与精密工作台",
                link: "/guide/agent-workbench",
              },
              {
                text: "Agentic Harness 与零编译插件体系",
                link: "/guide/plugins-and-harness",
              },
              {
                text: "双向灵活 MCP 接入指南 (Claude/Cursor)",
                link: "/guide/mcp-server",
              },
              { text: "AI 自愈与企业测试套件", link: "/guide/automation-ai" },
            ],
          },
          {
            text: "企业实验室与安全合规",
            items: [
              {
                text: "真机实验室硬件 BOM 与防鼓包指南",
                link: "/guide/hardware-lab-bom",
              },
              {
                text: "金融与高安全 App 测试最佳实践",
                link: "/guide/financial-security",
              },
              { text: "PostgreSQL + Redis 高可用运维", link: "/guide/enterprise-ha" },
            ],
          },
          {
            text: "参考手册",
            items: [
              { text: "REST API 与 12 字节二进制协议", link: "/reference/api-protocol" },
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
          message: "基于 Apache-2.0 许可证开源发布 · 100% Zero-CGO 纯静态构建",
          copyright: "Copyright © 2026 AeroTest Contributors",
        },
      },
    },
    en: {
      label: "English",
      lang: "en-US",
      link: "/en/",
      title: "AeroTest",
      description:
        "Zero-dependency single-binary physical device runtime, Native MCP Server for AI Coding Agents, and Open-Core Enterprise QA Studio for Android, iOS, and HarmonyOS NEXT",
      themeConfig: {
        nav: [
          { text: "Home", link: "/en/" },
          { text: "Why AeroTest", link: "/en/guide/why-aerotest" },
          { text: "Getting Started", link: "/en/guide/getting-started" },
          { text: "AI Workbench", link: "/en/guide/agent-workbench" },
          { text: "MCP", link: "/en/guide/mcp-server" },
          {
            text: "Enterprise Playbooks",
            items: [
              {
                text: "Device Lab Hardware BOM & Anti-Swelling",
                link: "/en/guide/hardware-lab-bom",
              },
              {
                text: "Financial Security (FLAG_SECURE & Blind Watermarks)",
                link: "/en/guide/financial-security",
              },
              {
                text: "PostgreSQL + Redis Enterprise HA",
                link: "/en/guide/enterprise-ha",
              },
            ],
          },
          { text: "API & Protocol", link: "/en/reference/api-protocol" },
          {
            text: "v0.3.0",
            items: [
              {
                text: "GitHub Releases",
                link: "https://github.com/EricChan-dev/aerotest/releases",
              },
              {
                text: "GHCR Container Images",
                link: "https://github.com/EricChan-dev/aerotest/pkgs/container/aerotest",
              },
            ],
          },
        ],
        sidebar: [
          {
            text: "Strategy & Core Setup",
            items: [
              {
                text: "Why AeroTest? (Architecture Gap)",
                link: "/en/guide/why-aerotest",
              },
              { text: "Getting Started (4 Run Modes)", link: "/en/guide/getting-started" },
              { text: "Zero-CGO Architecture & Compatibility", link: "/en/guide/architecture" },
              { text: "Tri-Platform Setup (Android/iOS/HarmonyOS)", link: "/en/guide/devices" },
            ],
          },
          {
            text: "AI Agents & Test Engineering",
            items: [
              {
                text: "AI Agent Workbench & Precision Studio",
                link: "/en/guide/agent-workbench",
              },
              {
                text: "Agentic Harness & Zero-Compile Plugins",
                link: "/en/guide/plugins-and-harness",
              },
              {
                text: "Bidirectional MCP Guide (Claude/Cursor/Trae)",
                link: "/en/guide/mcp-server",
              },
              { text: "AI Self-Healing & Test Suites", link: "/en/guide/automation-ai" },
            ],
          },
          {
            text: "Enterprise Lab & Security",
            items: [
              {
                text: "Hardware Lab BOM & Anti-Swelling",
                link: "/en/guide/hardware-lab-bom",
              },
              {
                text: "Financial & High-Security Best Practices",
                link: "/en/guide/financial-security",
              },
              { text: "PostgreSQL + Redis Enterprise HA", link: "/en/guide/enterprise-ha" },
            ],
          },
          {
            text: "Reference",
            items: [
              { text: "REST API & 12-Byte Wire Protocol", link: "/en/reference/api-protocol" },
            ],
          },
        ],
        outline: {
          label: "On this page",
          level: [2, 3],
        },
        footer: {
          message: "Released under the Apache-2.0 License · 100% Zero-CGO Static Binaries",
          copyright: "Copyright © 2026 AeroTest Contributors",
        },
      },
    },
  },
});
