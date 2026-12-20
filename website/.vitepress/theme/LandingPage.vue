<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
import './landing.css'

const isDark = ref(false)
const scrolled = ref(false)
let revealObserver = null

const onScroll = () => {
  scrolled.value = window.scrollY > 18
}

const toggleTheme = () => {
  isDark.value = !isDark.value
  document.documentElement.classList.toggle('dark', isDark.value)
  try {
    localStorage.setItem('vitepress-theme-appearance', isDark.value ? 'dark' : 'light')
  } catch {
    // ignore storage denial
  }
}

onMounted(() => {
  const stored = localStorage.getItem('vitepress-theme-appearance') || 'auto'
  const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches
  const dark = stored === 'dark' || (stored === 'auto' && prefersDark)
  document.documentElement.classList.toggle('dark', dark)
  isDark.value = dark

  onScroll()
  window.addEventListener('scroll', onScroll, { passive: true })

  const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  if (reduceMotion || !('IntersectionObserver' in window)) return

  document.documentElement.classList.add('fs-reveal-ready')
  revealObserver = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        entry.target.classList.add('is-visible')
        revealObserver?.unobserve(entry.target)
      }
    },
    { rootMargin: '0px 0px -8% 0px', threshold: 0.08 },
  )
  for (const el of document.querySelectorAll('.fs-reveal')) revealObserver.observe(el)
})

onBeforeUnmount(() => {
  window.removeEventListener('scroll', onScroll)
  revealObserver?.disconnect()
  revealObserver = null
  document.documentElement.classList.remove('fs-reveal-ready')
})
</script>

<template>
  <div class="fs-landing">
    <header class="fs-nav" :class="{ 'is-scrolled': scrolled }">
      <div class="fs-wrap fs-nav-inner">
        <a class="fs-brand" href="/" aria-label="FlashShell 首页">
          <span class="fs-brand-mark" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M6.5 8.5 11.5 12l-5 3.5" /><path d="M13.5 16H18" />
            </svg>
          </span>
          <span class="fs-brand-name">FlashShell</span>
        </a>

        <nav class="fs-nav-links" aria-label="页面导航">
          <a href="#capabilities">能力</a>
          <a href="#workflow">工作流</a>
          <a href="#security">安全</a>
          <a href="#compare">对比</a>
        </nav>

        <div class="fs-nav-actions">
          <a class="fs-nav-text" href="/guide/quick-start">快速开始</a>
          <button
            type="button"
            class="fs-theme-btn"
            :aria-label="isDark ? '切换到浅色外观' : '切换到深色外观'"
            :title="isDark ? '切换到浅色外观' : '切换到深色外观'"
            @click="toggleTheme"
          >
            <svg v-if="!isDark" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M20.5 14.5A8.5 8.5 0 1 1 9.5 3.5a7 7 0 0 0 11 11Z" />
            </svg>
            <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
            </svg>
          </button>
          <a class="fs-nav-download" href="/download">
            下载
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M12 3v12M7 11l5 5 5-5M5 20h14" />
            </svg>
          </a>
        </div>
      </div>
    </header>

    <main>
      <section class="fs-hero" aria-labelledby="fs-hero-title">
        <div class="fs-wrap fs-hero-inner">
          <div class="fs-hero-copy">
            <div class="fs-eyebrow">
              <span class="fs-pulse" aria-hidden="true" />
              <span>LOCAL-FIRST OPERATIONS WORKSPACE</span>
              <span class="fs-version">v1.1</span>
            </div>
            <h1 id="fs-hero-title">
              终端是起点，<br />
              <span class="fs-gradient-text">不是全部。</span>
            </h1>
            <p class="fs-hero-lead">
              FlashShell 把多会话 SSH / SFTP 终端、YAML 流水线、Docker、Nginx 证书与
              MCP 审批收进一个本地桌面工作台——少切窗口，多做判断。
            </p>
            <div class="fs-hero-actions">
              <a class="fs-btn fs-btn--bright" href="/download">
                下载 FlashShell
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M5 12h14M13 6l6 6-6 6" />
                </svg>
              </a>
              <a class="fs-btn fs-btn--ghost" href="/guide/quick-start">
                5 分钟快速开始
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M5 12h14M13 6l6 6-6 6" />
                </svg>
              </a>
            </div>
            <ul class="fs-hero-meta" aria-label="发布与许可">
              <li>macOS Apple Silicon</li>
              <li>Windows x64</li>
              <li>MIT 开源</li>
            </ul>
          </div>

          <div class="fs-hero-visual">
            <span class="fs-hero-glow fs-hero-glow--cyan" aria-hidden="true" />
            <span class="fs-hero-glow fs-hero-glow--violet" aria-hidden="true" />
            <div class="fs-app-frame">
              <div class="fs-frame-bar" aria-hidden="true">
                <span class="fs-frame-dots"><i /><i /><i /></span>
                <span class="fs-frame-title">FlashShell — 运维指挥台</span>
                <span class="fs-frame-tag">WORKSPACE</span>
              </div>
              <img
                src="/app-home.png"
                alt="FlashShell 桌面端运维指挥台首页"
                width="1440"
                height="1000"
                loading="eager"
                decoding="async"
              />
            </div>

            <div class="fs-float-card fs-float-card--one" aria-hidden="true">
              <span class="fs-float-icon">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M5 8l4 4-4 4M12 16h7" />
                </svg>
              </span>
              <span>
                <strong>SSH / SFTP / PTY</strong>
                <small>连接与文件，同一现场</small>
              </span>
            </div>
            <div class="fs-float-card fs-float-card--two" aria-hidden="true">
              <span class="fs-float-status" />
              <span>
                <strong>MCP 审批通过</strong>
                <small>每一步都有记录</small>
              </span>
            </div>
          </div>
        </div>

        <div class="fs-wrap fs-hero-strip" aria-label="核心能力关键词">
          <span>SSH / SFTP</span><i aria-hidden="true" />
          <span>LOCAL PTY</span><i aria-hidden="true" />
          <span>YAML PIPELINES</span><i aria-hidden="true" />
          <span>DOCKER</span><i aria-hidden="true" />
          <span>NGINX CERTS</span><i aria-hidden="true" />
          <span>MCP GOVERNANCE</span><i aria-hidden="true" />
          <span>VAULT</span>
        </div>
      </section>

      <section id="capabilities" class="fs-section fs-capabilities" aria-labelledby="fs-capabilities-title">
        <div class="fs-wrap">
          <header class="fs-section-head fs-reveal">
            <div>
              <span class="fs-kicker">ONE WORKSPACE · SIX SURFACES</span>
              <h2 id="fs-capabilities-title">一台主机的事，<br />不必分给五个工具。</h2>
            </div>
            <p>
              从第一次连接到发布后的排查，上下文始终留在同一个桌面里。
              高级能力按主机启用、按需加载，不打扰日常操作。
            </p>
          </header>

          <div class="fs-bento">
            <article class="fs-card fs-card--terminal fs-reveal">
              <div class="fs-card-copy">
                <span class="fs-card-kicker">TERMINAL</span>
                <h3>多会话终端，真正能干活</h3>
                <p>SSH 与本机 PTY 并肩运行，最多四窗格分屏与一键广播；搜索、日志高亮、命令片段和会话恢复都在手边。</p>
              </div>
              <div class="fs-term-demo" aria-hidden="true">
                <div class="fs-term-tabs">
                  <span class="active">核心网关</span><span>订单服务</span><span>本机</span><em>+</em>
                </div>
                <div class="fs-term-body">
                  <div><b>$</b> ssh ops@10.24.8.16 <i>connected</i></div>
                  <div><b>&gt;</b> systemctl status order-api</div>
                  <div class="is-dim">Active: active (running) · 2h 14m</div>
                  <div><b>$</b> <span class="fs-caret" /></div>
                </div>
              </div>
              <ul class="fs-tags">
                <li>4 窗格分屏</li><li>命令广播</li><li>会话保活</li><li>本机 PTY</li>
              </ul>
            </article>

            <article class="fs-card fs-card--task fs-reveal" style="--reveal-delay: 60ms">
              <div class="fs-card-copy">
                <span class="fs-card-kicker">PIPELINE</span>
                <h3>YAML 流水线，也能可视化编排</h3>
                <p>本地构建与远程步骤自由混排。条件、重试、失败策略与干跑都可控，保存后仍是可审阅的 YAML。</p>
              </div>
              <pre class="fs-code" aria-label="任务配置示例"><code><span class="c"># config.yaml</span>
<span class="k">projects</span>:
  - <span class="k">name</span>: <span class="s">生产发布</span>
    <span class="k">subprojects</span>:
      - <span class="k">name</span>: <span class="s">上线订单服务</span>
        <span class="k">commands</span>:
          - <span class="k">type</span>: <span class="s">remote</span>
            <span class="k">steps</span>:
              - <span class="k">cmd</span>: <span class="s">make build</span>
              - <span class="k">cmd</span>: <span class="s">systemctl restart order-api</span>
                <span class="k">retry</span>: <span class="n">3</span>
                <span class="k">on_fail</span>: <span class="s">abort</span></code></pre>
              <ul class="fs-tags">
                <li>when / retry / on_fail</li><li>干跑</li><li>${KEY} 变量</li>
              </ul>
            </article>

            <article class="fs-card fs-card--sftp fs-reveal">
              <div class="fs-card-copy">
                <span class="fs-card-kicker">SFTP</span>
                <h3>文件留在终端里</h3>
                <p>拖拽上传、文件夹增量同步、权限管理、Monaco 内置编辑与外置应用回传，不必再开一个客户端。</p>
              </div>
              <div class="fs-file-demo" aria-hidden="true">
                <div class="fs-file-row">
                  <span class="fs-file-icon">ZIP</span>
                  <span class="fs-file-name"><strong>order-api-1.8.4.tar.gz</strong><small>上传中 · 62%</small></span>
                  <em>18.6 MB</em>
                </div>
                <div class="fs-progress"><span /></div>
                <div class="fs-file-row">
                  <span class="fs-file-icon is-code">{ }</span>
                  <span class="fs-file-name"><strong>deploy/values.yaml</strong><small>本地修改后回传</small></span>
                  <em class="ok">已同步</em>
                </div>
              </div>
              <ul class="fs-tags"><li>文件夹同步</li><li>Monaco 编辑</li><li>并发队列</li></ul>
            </article>

            <article class="fs-card fs-card--ops fs-reveal" style="--reveal-delay: 60ms">
              <div class="fs-card-copy">
                <span class="fs-card-kicker">LIVE OPS</span>
                <h3>容器与现场，一眼看清</h3>
                <p>Docker 容器启停、日志跟随与容器终端，加上 CPU、内存、磁盘、进程和端口监控，同屏完成判断。</p>
              </div>
              <div class="fs-ops-demo" aria-hidden="true">
                <div class="fs-metric-row">
                  <span>CPU</span><div class="fs-meter"><i style="width: 34%" /></div><em>34%</em>
                </div>
                <div class="fs-metric-row">
                  <span>MEM</span><div class="fs-meter is-violet"><i style="width: 58%" /></div><em>58%</em>
                </div>
                <div class="fs-container-row">
                  <span class="fs-status-dot" /><strong>order-api</strong><code>8000→8080</code><em>running</em>
                </div>
                <div class="fs-container-row">
                  <span class="fs-status-dot is-muted" /><strong>redis</strong><code>6379→6379</code><em>paused</em>
                </div>
              </div>
              <ul class="fs-tags"><li>Docker 面板</li><li>容器日志</li><li>资源监控</li></ul>
            </article>

            <article class="fs-card fs-card--cert fs-reveal" style="--reveal-delay: 120ms">
              <div class="fs-card-copy">
                <span class="fs-card-kicker">CERTIFICATES</span>
                <h3>证书到期，现场处理</h3>
                <p>盘点 Nginx 实际加载的证书，按需续期或由本机 ACME 直接签发并原地部署。全部手动触发，不驻留后台任务。</p>
              </div>
              <div class="fs-cert-demo" aria-hidden="true">
                <div class="fs-cert-head"><span>域名</span><span>剩余</span><span>签发</span></div>
                <div class="fs-cert-row"><strong>api.example.com</strong><em class="warn">12 天</em><span>本地 ACME</span></div>
                <div class="fs-cert-row"><strong>*.example.com</strong><em>46 天</em><span>certbot</span></div>
                <div class="fs-cert-row"><strong>console.example.com</strong><em>71 天</em><span>本地 ACME</span></div>
              </div>
              <ul class="fs-tags"><li>HTTP-01 / DNS-01</li><li>nginx -t 后重载</li><li>远端零依赖</li></ul>
            </article>

            <article class="fs-card fs-card--mcp fs-reveal">
              <div class="fs-mcp-copy">
                <span class="fs-card-kicker">MCP GOVERNANCE</span>
                <h3>给 AI 一条受控的通道，<br />不是一串万能 SSH 密钥。</h3>
                <p>
                  通过 MCP 把服务器、终端、文件、Docker 与 Nginx 工具交给 AI 客户端。
                  每次调用都经过 Token 作用域、主机策略与审批队列；高危命令会停下等你决定。
                </p>
                <a class="fs-text-link fs-text-link--light" href="/features/mcp">
                  查看 MCP 治理机制
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M5 12h14M13 6l6 6-6 6" />
                  </svg>
                </a>
                <ul class="fs-tags fs-tags--dark">
                  <li>Scoped Token</li><li>五档策略</li><li>审批 / 超时拒绝</li><li>审计导出</li><li>密钥脱敏</li>
                </ul>
              </div>
              <div class="fs-approval-demo" aria-hidden="true">
                <div class="fs-approval-top">
                  <span><i class="fs-approval-dot" />待审批 · MCP</span>
                  <em>剩余 04:38</em>
                </div>
                <code class="fs-approval-cmd">systemctl restart order-api</code>
                <div class="fs-approval-meta">
                  <span>服务器 <b>生产网关</b></span>
                  <span>来源 <b>Cursor</b></span>
                  <span>策略 <b>approval</b></span>
                </div>
                <div class="fs-approval-actions">
                  <span class="is-deny">拒绝</span>
                  <span class="is-allow">放行</span>
                </div>
                <div class="fs-approval-log">
                  <span>mcp.terminal.exec</span><span>2026-12-20 21:04:12</span><span>已记录</span>
                </div>
              </div>
            </article>
          </div>
        </div>
      </section>

      <section id="workflow" class="fs-section fs-workflow" aria-labelledby="fs-workflow-title">
        <div class="fs-wrap">
          <header class="fs-section-head fs-section-head--center fs-reveal">
            <div>
              <span class="fs-kicker">ONE CONTINUOUS LOOP</span>
              <h2 id="fs-workflow-title">从一条命令，<br />到一次可回看的操作。</h2>
            </div>
            <p>连接、执行、排查、治理不是四个软件，而是同一条工作流里的四个时刻。</p>
          </header>

          <ol class="fs-steps">
            <li class="fs-step fs-reveal">
              <span class="fs-step-no">01</span>
              <h3>接入</h3>
              <p>添加主机或导入现有客户端会话；支持跳板链、代理覆盖、旧设备兼容与 Host Key 指纹确认。</p>
              <span class="fs-step-meta">Xshell · FinalShell · OpenSSH · PuTTY · MobaXterm · SecureCRT</span>
            </li>
            <li class="fs-step fs-reveal" style="--reveal-delay: 70ms">
              <span class="fs-step-no">02</span>
              <h3>编排与执行</h3>
              <p>可视化编辑器与 YAML 同源。先干跑确认步骤，再执行本地与远程混排任务，实时查看 ANSI 输出。</p>
              <span class="fs-step-meta">Project → SubProject → Command → Step</span>
            </li>
            <li class="fs-step fs-reveal" style="--reveal-delay: 140ms">
              <span class="fs-step-no">03</span>
              <h3>现场排查</h3>
              <p>任务与终端各自保活。失败后直接进入主机分屏，查日志、改文件、看资源、进容器，无需重新建立上下文。</p>
              <span class="fs-step-meta">Shell · SFTP · Monitor · Docker · Tunnel</span>
            </li>
            <li class="fs-step fs-reveal" style="--reveal-delay: 210ms">
              <span class="fs-step-no">04</span>
              <h3>治理与回看</h3>
              <p>敏感凭据进保险库，AI 调用走受控 MCP 通道。谁在何时对哪台主机做了什么，都有地方查。</p>
              <span class="fs-step-meta">Vault · MCP Approval · Audit · Redaction</span>
            </li>
          </ol>
        </div>
      </section>

      <section id="security" class="fs-section fs-security" aria-labelledby="fs-security-title">
        <div class="fs-wrap fs-security-inner">
          <div class="fs-security-copy fs-reveal">
            <span class="fs-kicker fs-kicker--on-dark">SECURITY BY DEFAULT</span>
            <h2 id="fs-security-title">AI 能做什么，<br />由你逐层决定。</h2>
            <p>
              FlashShell 不把 SSH 密钥交给模型。MCP 的每次调用都要同时穿过 Token 作用域、
              主机 AI 策略与审批 / 黑名单；需要时，还把本机凭据锁进保险库。
            </p>
            <a class="fs-text-link fs-text-link--light" href="/features/mcp">
              查看安全与 MCP 文档
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M5 12h14M13 6l6 6-6 6" />
              </svg>
            </a>
          </div>

          <div class="fs-security-panel fs-reveal" style="--reveal-delay: 80ms">
            <div class="fs-policy-title">
              <span>HOST AI POLICY</span>
              <small>按主机独立设置，默认 disabled</small>
            </div>
            <div class="fs-policy-chain" aria-label="主机 AI 策略档位">
              <span class="is-off">disabled</span>
              <span>readonly</span>
              <span class="is-active">approval</span>
              <span>allowlist</span>
              <span>trusted</span>
            </div>
            <div class="fs-guard-grid">
              <div>
                <span class="fs-guard-label">TOKEN</span>
                <strong>只存 SHA-256</strong>
                <p>明文仅签发时展示一次；可按主机范围与 IP 白名单限域。</p>
              </div>
              <div>
                <span class="fs-guard-label">APPROVAL</span>
                <strong>高危先停下</strong>
                <p>审批队列会标明工具、服务器、来源与命令摘要，超时自动拒绝。</p>
              </div>
              <div>
                <span class="fs-guard-label">AUDIT</span>
                <strong>调用可检索、可导出</strong>
                <p>记录放行、拒绝与拦截决策；支持危险命令黑名单和出站白名单。</p>
              </div>
              <div>
                <span class="fs-guard-label">VAULT</span>
                <strong>AES-256-GCM</strong>
                <p>数据密钥优先存系统钥匙串；可选 Argon2id 主密码、空闲锁定与断开远程会话。</p>
              </div>
            </div>
          </div>
        </div>
      </section>

      <section id="compare" class="fs-section fs-compare" aria-labelledby="fs-compare-title">
        <div class="fs-wrap">
          <header class="fs-section-head fs-section-head--center fs-reveal">
            <div>
              <span class="fs-kicker">LESS CONTEXT SWITCHING</span>
              <h2 id="fs-compare-title">把切换成本，<br />留在过去。</h2>
            </div>
            <p>FlashShell 不试图替代你的判断，只负责让判断所需的现场更快聚到一起。</p>
          </header>

          <div class="fs-compare-board fs-reveal">
            <div class="fs-compare-head">
              <span>场景</span>
              <strong>工具各管一段</strong>
              <strong class="is-new">FlashShell</strong>
            </div>
            <div class="fs-compare-row">
              <span class="fs-compare-label">连接与文件</span>
              <p>终端、SFTP 客户端、会话导入工具来回切换</p>
              <p class="is-new">多会话终端、SFTP、监控、隧道与导入在同一个窗口</p>
            </div>
            <div class="fs-compare-row">
              <span class="fs-compare-label">发布与排障</span>
              <p>流水线跑在别处，失败后另开终端重新登录找日志</p>
              <p class="is-new">任务与 Shell 各自保活，失败后可立即回到同一台主机现场</p>
            </div>
            <div class="fs-compare-row">
              <span class="fs-compare-label">AI 接入</span>
              <p>要么没有权限，要么交出一把全权 SSH 密钥</p>
              <p class="is-new">Scoped Token、主机策略、人工审批与可检索审计</p>
            </div>
            <div class="fs-compare-row">
              <span class="fs-compare-label">凭据安全</span>
              <p>密码散落在脚本、终端配置与临时笔记里</p>
              <p class="is-new">AES-256-GCM 保险库、系统钥匙串、主密码与空闲锁定</p>
            </div>
            <div class="fs-compare-row">
              <span class="fs-compare-label">证书与容器</span>
              <p>登录服务器手敲命令，状态靠记忆和零散脚本</p>
              <p class="is-new">Docker 面板与 Nginx 证书盘点 / 续期，直接贴着主机配置工作</p>
            </div>
          </div>
        </div>
      </section>

      <section class="fs-final" aria-labelledby="fs-final-title">
        <div class="fs-wrap">
          <div class="fs-final-card fs-reveal">
            <span class="fs-final-glow" aria-hidden="true" />
            <div class="fs-final-copy">
              <span class="fs-kicker fs-kicker--on-dark">OPEN SOURCE · MIT</span>
              <h2 id="fs-final-title">把下一个发布，<br />放进同一个窗口。</h2>
              <p>本地优先、开源可审阅。Go + Wails + Vue，数据留在你自己的机器上。</p>
            </div>
            <div class="fs-final-actions">
              <a class="fs-btn fs-btn--bright" href="/download">
                下载 FlashShell
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M12 3v12M7 11l5 5 5-5M5 20h14" />
                </svg>
              </a>
              <a class="fs-btn fs-btn--ghost" href="https://github.com/ZengLiangl/FlashShell" target="_blank" rel="noopener">
                在 GitHub 查看源码
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M5 12h14M13 6l6 6-6 6" />
                </svg>
              </a>
            </div>
            <ul class="fs-stack-list" aria-label="技术栈">
              <li>Go 1.23</li><li>Wails v2.11</li><li>Vue 3</li><li>xterm.js</li><li>Monaco</li><li>MCP Go SDK</li><li>AES-256-GCM</li><li>Argon2id</li>
            </ul>
          </div>
        </div>
      </section>
    </main>

    <footer class="fs-footer">
      <div class="fs-wrap">
        <div class="fs-footer-top">
          <div class="fs-footer-brand">
            <a class="fs-brand" href="/" aria-label="FlashShell 首页">
              <span class="fs-brand-mark" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M6.5 8.5 11.5 12l-5 3.5" /><path d="M13.5 16H18" />
                </svg>
              </span>
              <span class="fs-brand-name">FlashShell</span>
            </a>
            <p>本地优先的桌面运维工作台。把终端、流水线与运维现场，收进一个窗口。</p>
          </div>
          <div class="fs-footer-links">
            <div>
              <strong>产品</strong>
              <a href="/features/shell">Shell 工作台</a>
              <a href="/features/tasks">YAML 任务流水线</a>
              <a href="/features/sftp">SFTP 与文件</a>
              <a href="/features/operations">Docker / 监控 / 证书</a>
              <a href="/features/mcp">MCP 与审计</a>
            </div>
            <div>
              <strong>开始</strong>
              <a href="/guide/quick-start">快速开始</a>
              <a href="/guide/installation">安装与构建</a>
              <a href="/download">下载</a>
              <a href="/faq">常见问题</a>
              <a href="https://github.com/ZengLiangl/FlashShell/releases" target="_blank" rel="noopener">Release Notes</a>
            </div>
            <div>
              <strong>源码</strong>
              <a href="https://github.com/ZengLiangl/FlashShell" target="_blank" rel="noopener">GitHub</a>
              <a href="https://github.com/ZengLiangl/FlashShell/blob/master/LICENSE" target="_blank" rel="noopener">MIT License</a>
              <a href="https://github.com/ZengLiangl/FlashShell/issues" target="_blank" rel="noopener">Issues</a>
            </div>
          </div>
        </div>
        <div class="fs-footer-bottom">
          <span>© 2026 FlashShell</span>
          <span>macOS Apple Silicon · Windows x64 · 更多平台可从源码构建</span>
        </div>
      </div>
    </footer>
  </div>
</template>
