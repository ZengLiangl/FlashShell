<template>
  <section
    v-if="state !== 'absent'"
    class="machine-form-section is-span nginx-cert-section"
    :class="{ 'is-compact': state === 'unknown' }"
  >
    <header class="machine-form-section-head nginx-cert-head">
      <el-icon><Lock /></el-icon>
      <span>Nginx 证书 / 续期</span>
      <el-tooltip
        v-if="state === 'present' && expiringSoonCerts.length"
        placement="top"
        effect="dark"
        :show-after="80"
      >
        <template #content>
          <div class="nginx-cert-warning-tip">
            <div class="nginx-cert-warning-tip-title">以下证书已过期或将在 5 天内到期：</div>
            <div
              v-for="item in expiringSoonCerts.slice(0, 8)"
              :key="item.id"
              class="nginx-cert-warning-tip-row"
            >
              {{ primaryDomain(item) }}：{{ daysLeftSummary(item) }}
            </div>
            <div v-if="expiringSoonCerts.length > 8" class="nginx-cert-warning-tip-more">
              另有 {{ expiringSoonCerts.length - 8 }} 张证书已过期或将在 5 天内到期
            </div>
          </div>
        </template>
        <span
          class="nginx-cert-head-warning"
          role="img"
          :aria-label="`${expiringSoonCerts.length} 张证书已过期或将在 5 天内到期`"
        >
          <el-icon><WarningFilled /></el-icon>
        </span>
      </el-tooltip>
      <span class="nginx-cert-head-note">到期自动判定 · 续期由你手动触发</span>
      <div v-if="state === 'present'" class="nginx-cert-head-actions">
        <el-button
          size="small"
          :disabled="connectionChanged"
          @click="openACMESettings"
        >
          <span>本地 ACME</span>
          <span v-if="acmeProviders.length" class="nginx-cert-acme-count">({{ acmeProviders.length }})</span>
        </el-button>
        <el-button
          size="small"
          :loading="refreshing"
          :disabled="actionsDisabled"
          @click="doRefresh"
        >
          <el-icon><Refresh /></el-icon>
          <span>刷新</span>
        </el-button>
        <el-dropdown trigger="click" @command="onMoreCommand">
          <el-button size="small" :disabled="connectionChanged">
            更多
            <el-icon class="el-icon--right"><ArrowDown /></el-icon>
          </el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="rescan" :disabled="actionsDisabled">重新扫描</el-dropdown-item>
              <el-dropdown-item command="copy-path" :disabled="!copyableCertPath">复制证书路径</el-dropdown-item>
              <el-dropdown-item command="show-error" :disabled="!hasAnyError">查看最近一次错误</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </header>

    <div v-if="state === 'unknown'" class="nginx-cert-unknown">
      <div class="nginx-cert-unknown-copy">
        <strong>检测主机上的 Nginx</strong>
        <span class="field-hint">只读探测；确认存在后才会显示证书清单。</span>
      </div>
      <p v-if="connectionChanged" class="nginx-cert-notice">连接配置已修改，保存后重新检测</p>
      <p v-if="displayError" class="nginx-cert-inline-error">{{ displayError }}</p>
      <div class="nginx-cert-unknown-actions">
        <el-button
          type="primary"
          size="small"
          :loading="detecting || loadingView"
          :disabled="connectionChanged || detecting || loadingView"
          @click="doDetect"
        >
          检测 Nginx
        </el-button>
        <el-button v-if="displayError && !detecting" size="small" :disabled="connectionChanged" @click="doDetect">
          重试
        </el-button>
      </div>
    </div>

    <div v-else class="nginx-cert-present">
      <p v-if="connectionChanged" class="nginx-cert-notice">连接配置已修改，保存后重新检测</p>

      <div class="nginx-cert-summary">
        <div class="nginx-cert-summary-main">
          <div class="nginx-cert-summary-title">{{ identityLine }}</div>
          <div class="nginx-cert-summary-sub">已保存配置 · 上次扫描 {{ scanTimeLabel }}（服务器时间）· 剩余天数按扫描时服务器时间计算</div>
        </div>
        <div class="nginx-cert-summary-side">
          <span v-if="nearestExpiryLabel" class="nginx-cert-expiry">{{ nearestExpiryLabel }}</span>
          <span class="nginx-cert-threshold">续期阈值 {{ thresholdDays }} 天</span>
        </div>
      </div>

      <div v-if="!hasCertbot && !acmeProviders.length" class="nginx-cert-install-banner">
        <div class="nginx-cert-install-copy">
          <el-icon><WarningFilled /></el-icon>
          <div>
            <strong>主机未安装 certbot（无需安装）</strong>
            <span v-if="canAutoInstallCertbot">
              普通域名可直接点击行内「本地签发」走本地 ACME + HTTP-01（免 DNS 服务商、免 certbot）；通配符域名可点击右侧配置 DNS-01。
            </span>
            <span v-else>
              可使用本地 ACME 签发（部署仍需 root 或免密 sudo），或在主机手动安装 certbot。
            </span>
          </div>
        </div>
        <div class="nginx-cert-install-actions">
          <el-button
            type="primary"
            size="small"
            :disabled="connectionChanged"
            @click="openACMESettings"
          >
            本地 ACME 设置
          </el-button>
          <el-button
            size="small"
            :loading="installingCertbot"
            :disabled="installCertbotDisabled"
            @click="onInstallCertbot"
          >
            安装 certbot
          </el-button>
        </div>
      </div>

      <el-alert
        v-if="displayError"
        :title="displayError"
        type="error"
        :closable="false"
        show-icon
        class="nginx-cert-alert"
      />

      <div v-if="externalOperationHint" class="nginx-cert-operation">
        {{ externalOperationHint }}
      </div>

      <div v-if="operationText" class="nginx-cert-progress">
        <el-icon class="is-loading"><Loading /></el-icon>
        <span>{{ operationText }}</span>
      </div>

      <div v-if="!hasSnapshot" class="nginx-cert-empty">
        尚未扫描证书清单，请点击「刷新」。
      </div>
      <div v-else-if="!certificates.length" class="nginx-cert-empty">
        配置中未找到 ssl_certificate
      </div>
      <template v-else>
        <el-table
          class="nginx-cert-table"
          :class="{ 'is-stale': stale }"
          :data="certificates"
          row-key="id"
          size="small"
          max-height="420"
          @expand-change="onExpandChange"
        >
          <el-table-column type="expand" width="34">
            <template #default="{ row }">
              <div class="nginx-cert-detail">
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">域名（SAN）</span>
                  <span class="nginx-cert-dd">{{ listText(row.domains) }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">server_name</span>
                  <span class="nginx-cert-dd">{{ listText(row.serverNames) }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">配置文件</span>
                  <span class="nginx-cert-dd">{{ listText(row.configFiles) }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">证书路径</span>
                  <span class="nginx-cert-dd mono">{{ row.certPath || '—' }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">私钥路径</span>
                  <span class="nginx-cert-dd mono">{{ row.keyPath || '—' }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">签发者</span>
                  <span class="nginx-cert-dd">{{ row.issuer || '—' }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">序列号</span>
                  <span class="nginx-cert-dd mono">{{ row.serial || '—' }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">SHA-256 指纹</span>
                  <span class="nginx-cert-dd mono">{{ row.fingerprint || '—' }}</span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">有效期</span>
                  <span class="nginx-cert-dd">
                    {{ formatDateTime(row.notBefore) }} 至 {{ formatDateTime(row.notAfter) }}
                  </span>
                </div>
                <div class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">续期方式</span>
                  <span class="nginx-cert-dd">
                    {{ row.renewable
                      ? (row.backend === 'acme'
                        ? (row.acmeChallenge === 'http-01'
                          ? '本地 ACME (HTTP-01 · 免 DNS 服务商)'
                          : `本地 ACME (DNS-01) · ${row.acmeProviderName || '—'}`)
                        : `certbot · lineage ${row.lineage}`)
                      : (row.reason || '仅支持查看') }}
                  </span>
                </div>
                <div v-if="row.lastAttemptError" class="nginx-cert-detail-row">
                  <span class="nginx-cert-dt">上次失败</span>
                  <span class="nginx-cert-dd nginx-cert-fail-text">
                    {{ formatDateTime(row.lastAttemptAt) }} · {{ friendlyError(row.lastAttemptError) }}
                  </span>
                </div>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="域名（主）" min-width="150">
            <template #default="{ row }">
              <span class="nginx-cert-domain" :title="listText(row.domains)">{{ primaryDomain(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="到期日" width="98">
            <template #default="{ row }">
              <span class="nginx-cert-nowrap">{{ formatDate(row.notAfter) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="剩余" width="72">
            <template #default="{ row }">
              <span class="nginx-cert-nowrap" :class="daysClass(row)">{{ daysLeftText(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="94">
            <template #default="{ row }">
              <el-tag size="small" :type="stateTagType(row.state)" effect="plain">{{ stateLabel(row.state) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="续期方式" width="96">
            <template #default="{ row }">
              <el-tooltip
                v-if="row.renewable && row.backend === 'acme'"
                :content="row.acmeChallenge === 'http-01'
                  ? '本地 ACME (HTTP-01 · 免 DNS 服务商)'
                  : `本地 ACME (DNS-01) · 服务商：${row.acmeProviderName || '—'}`"
                placement="top"
              >
                <span class="nginx-cert-backend">本地 ACME</span>
              </el-tooltip>
              <el-tooltip v-else-if="row.renewable" :content="`certbot lineage: ${row.lineage || '—'}`" placement="top">
                <span class="nginx-cert-backend">certbot</span>
              </el-tooltip>
              <el-tooltip v-else :content="row.reason || row.issueAcmeHttpReason || row.issueAcmeReason || '仅支持查看'" placement="top">
                <span class="nginx-cert-backend is-muted">{{ noRenewLabel(row) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="154" align="right">
            <template #default="{ row }">
              <el-button
                v-if="row.renewable"
                size="small"
                text
                type="primary"
                :loading="renewingId === row.id"
                :disabled="actionsDisabled"
                @click="onRowRenew(row)"
              >
                {{ rowActionLabel(row) }}
              </el-button>
              <div v-else-if="row.canIssueAcmeHttp || row.canIssueAcme || row.canIssue" class="nginx-cert-row-actions">
                <el-tooltip
                  v-if="row.canIssueAcmeHttp || row.canIssueAcme"
                  :content="row.canIssueAcmeHttp
                    ? '通过本机 ACME 签发并部署（支持免 DNS 服务商 HTTP-01 或 DNS-01，远端无需 certbot）'
                    : '通过本机 ACME + DNS-01 签发并部署到当前路径（远端无需 certbot）'"
                  placement="top"
                >
                  <el-button
                    size="small"
                    text
                    type="primary"
                    :loading="issuingId === row.id"
                    :disabled="actionsDisabled"
                    @click="onRowIssueACME(row)"
                  >
                    本地签发
                  </el-button>
                </el-tooltip>
                <el-tooltip
                  v-if="row.canIssue"
                  :content="row.issueReason || '用主机 certbot (HTTP-01) 签发并接管当前证书'"
                  placement="top"
                >
                  <el-button
                    size="small"
                    text
                    type="warning"
                    :loading="issuingId === row.id"
                    :disabled="actionsDisabled"
                    @click="onRowIssue(row)"
                  >
                    {{ (row.canIssueAcmeHttp || row.canIssueAcme) ? 'certbot' : '签发' }}
                  </el-button>
                </el-tooltip>
              </div>
              <el-button
                v-else-if="needsACMEProviderSetup(row)"
                size="small"
                text
                type="primary"
                :disabled="connectionChanged"
                @click="openACMESettings"
              >
                配置 DNS
              </el-button>
              <el-tooltip v-else :content="row.issueAcmeHttpReason || row.issueAcmeReason || row.reason || '该证书没有可用的续期后端'" placement="top">
                <span class="nginx-cert-no-action">—</span>
              </el-tooltip>
            </template>
          </el-table-column>
        </el-table>

        <div v-if="view?.truncated" class="nginx-cert-truncated">
          清单已截断（最多显示 500 张证书）。
        </div>
        <div v-if="stale" class="nginx-cert-stale-note">
          当前显示上次成功扫描的清单；本次刷新/续期后的扫描未完成。
        </div>
      </template>

      <div class="nginx-cert-footer">
        <div class="nginx-cert-footer-main">
          <el-button
            type="primary"
            size="small"
            :loading="renewingAll"
            :disabled="actionsDisabled || dueCount === 0"
            @click="onRenewDue"
          >
            续期到期证书 ({{ dueCount }})
          </el-button>
          <span v-if="dueCount === 0" class="field-hint">
            {{ coolingDueCount > 0 ? '到期证书均在 12 小时失败冷却中，可在行内确认后单独续期' : '没有到期的证书' }}
          </span>
          <span v-else-if="dueCount > maxTargets" class="field-hint">
            单次最多续期 {{ maxTargets }} 张，确认时分批提示
          </span>
        </div>
        <p class="nginx-cert-disclaimer">
          续期由本地 ACME（DNS-01）或主机 certbot 执行；FlashShell 不创建后台任务，请勿在操作中途关闭应用。
        </p>
      </div>

      <div v-if="renewResult" class="nginx-cert-result">
        <div class="nginx-cert-result-head">
          <strong>最近一次续期结果</strong>
          <span class="nginx-cert-result-summary">{{ resultSummary }}</span>
          <el-button text size="small" class="nginx-cert-result-close" @click="renewResult = null">关闭</el-button>
        </div>
        <div v-if="renewResult.reloadError" class="nginx-cert-result-error">
          <strong>Nginx reload：</strong>{{ friendlyError(renewResult.reloadError) }}
        </div>
        <div v-if="renewResult.refreshError" class="nginx-cert-result-error">
          <strong>清单刷新：</strong>{{ friendlyError(renewResult.refreshError) }}
        </div>
        <ul v-if="allOutcomes.length" class="nginx-cert-outcome-list">
          <li v-for="(outcome, idx) in allOutcomes" :key="`${outcome.certificateId}-${outcome.result}-${idx}`" class="nginx-cert-outcome">
            <el-tag size="small" :type="outcomeTagType(outcome.result)" effect="light">
              {{ outcomeLabel(outcome.result) }}
            </el-tag>
            <span class="nginx-cert-outcome-domain">{{ outcomeDomain(outcome) }}</span>
            <span class="nginx-cert-outcome-message">{{ outcomeMessage(outcome) }}</span>
            <details v-if="outcome.output" class="nginx-cert-outcome-details">
              <summary>certbot 输出</summary>
              <pre>{{ outcome.output }}</pre>
            </details>
          </li>
        </ul>
      </div>

      <div v-if="issueResult" class="nginx-cert-result">
        <div class="nginx-cert-result-head">
          <strong>最近一次签发接管</strong>
          <span class="nginx-cert-result-summary">{{ issueResultSummary }}</span>
          <el-button text size="small" class="nginx-cert-result-close" @click="issueResult = null">关闭</el-button>
        </div>
        <div v-if="issueResult.reloadError" class="nginx-cert-result-error">
          <strong>Nginx reload：</strong>{{ friendlyError(issueResult.reloadError) }}
        </div>
        <div v-if="issueResult.refreshError" class="nginx-cert-result-error">
          <strong>清单刷新：</strong>{{ friendlyError(issueResult.refreshError) }}
        </div>
        <div v-if="issueResult.backupCertPath" class="nginx-cert-issue-backup">
          原证书已备份到 <span class="mono">{{ issueResult.backupCertPath }}</span><br>
          原私钥已备份到 <span class="mono">{{ issueResult.backupKeyPath }}</span>
        </div>
        <details v-if="issueResult.output" class="nginx-cert-outcome-details">
          <summary>{{ issueResult.backend === 'acme' ? '本地 ACME 提示' : 'certbot 输出' }}</summary>
          <pre>{{ issueResult.output }}</pre>
        </details>
      </div>
    </div>
  </section>

  <!-- 本地 ACME 账户与 DNS-01 服务商设置 -->
  <el-dialog
    v-model="acmeDialogVisible"
    title="本地 ACME + DNS-01 设置"
    width="560px"
    append-to-body
    destroy-on-close
  >
    <div class="nginx-acme-dialog">
      <p class="nginx-acme-intro">
        本地 ACME 客户端直接在本机完成 RFC 8555 签发与 DNS-01 验证，再通过 SSH 部署证书到现有 Nginx 路径，远端主机无需安装 certbot 或 acme.sh。
      </p>

      <div class="nginx-acme-card">
        <div class="nginx-acme-card-head">
          <strong>ACME 账户与 CA 目录</strong>
          <el-tag size="small" :type="acmeSettings.accountRegistered ? 'success' : 'info'" effect="plain">
            {{ acmeSettings.accountRegistered ? '已注册账号' : '首次签发自动注册' }}
          </el-tag>
        </div>
        <div class="nginx-acme-form-grid">
          <label class="nginx-acme-label">联系邮箱（可选）</label>
          <el-input
            v-model="acmeAccountForm.email"
            size="small"
            placeholder="例如 ops@example.com（用于 CA 到期通知）"
          />
          <label class="nginx-acme-label">CA 目录预设</label>
          <el-select v-model="acmePreset" size="small" @change="onACMEPresetChange">
            <el-option label="Let's Encrypt 正式环境" value="prod" />
            <el-option label="Let's Encrypt 测试环境（Staging）" value="staging" />
            <el-option label="自定义 ACME Directory URL" value="custom" />
          </el-select>
          <label class="nginx-acme-label">Directory URL</label>
          <el-input
            v-model="acmeAccountForm.caDir"
            size="small"
            :disabled="acmePreset !== 'custom'"
            placeholder="https://acme-v02.api.letsencrypt.org/directory"
          />
        </div>
        <div class="nginx-acme-card-foot">
          <el-button type="primary" size="small" :loading="savingACMESettings" @click="saveACMESettings">
            保存账户设置
          </el-button>
        </div>
      </div>

      <div class="nginx-acme-card">
        <div class="nginx-acme-card-head">
          <strong>已配置的 DNS 服务商</strong>
          <span class="nginx-acme-muted">凭据经本机凭据库加密存储，不写明文</span>
        </div>
        <div v-if="!acmeProviders.length" class="nginx-acme-empty">
          暂未配置 DNS 服务商，请在下方添加（支持 Cloudflare、阿里云 DNS、DNSPod）。
        </div>
        <div v-else class="nginx-acme-provider-list">
          <div v-for="p in acmeProviders" :key="p.id" class="nginx-acme-provider-row">
            <div class="nginx-acme-provider-info">
              <span class="nginx-acme-provider-name">{{ p.name }}</span>
              <el-tag size="small" effect="plain">{{ providerTypeLabel(p.type) }}</el-tag>
            </div>
            <el-button
              size="small"
              text
              type="danger"
              :loading="deletingProviderId === p.id"
              @click="onDeleteProvider(p)"
            >
              删除
            </el-button>
          </div>
        </div>
      </div>

      <div class="nginx-acme-card">
        <div class="nginx-acme-card-head">
          <strong>新增 DNS 服务商</strong>
        </div>
        <div class="nginx-acme-form-grid">
          <label class="nginx-acme-label">显示名称</label>
          <el-input v-model="providerForm.name" size="small" placeholder="例如 主站 Cloudflare" />

          <label class="nginx-acme-label">服务商类型</label>
          <el-select v-model="providerForm.type" size="small" @change="onProviderTypeChange">
            <el-option label="Cloudflare" value="cloudflare" />
            <el-option label="阿里云 DNS (AliDNS)" value="alidns" />
            <el-option label="腾讯云 DNSPod" value="dnspod" />
          </el-select>

          <template v-if="providerForm.type === 'cloudflare'">
            <label class="nginx-acme-label">API Token</label>
            <el-input
              v-model="providerForm.config.apiToken"
              size="small"
              type="password"
              show-password
              placeholder="需要 Zone:DNS:Edit 权限的 API Token"
            />
            <label class="nginx-acme-label">Zone ID（可选）</label>
            <el-input
              v-model="providerForm.config.zoneId"
              size="small"
              placeholder="留空时自动按域名查找"
            />
          </template>

          <template v-else-if="providerForm.type === 'alidns'">
            <label class="nginx-acme-label">AccessKey ID</label>
            <el-input
              v-model="providerForm.config.accessKeyId"
              size="small"
              placeholder="阿里云 RAM AccessKey ID"
            />
            <label class="nginx-acme-label">AccessKey Secret</label>
            <el-input
              v-model="providerForm.config.accessKeySecret"
              size="small"
              type="password"
              show-password
              placeholder="阿里云 RAM AccessKey Secret"
            />
            <label class="nginx-acme-label">主域名 Zone（可选）</label>
            <el-input
              v-model="providerForm.config.zone"
              size="small"
              placeholder="例如 example.com（留空时自动匹配）"
            />
          </template>

          <template v-else-if="providerForm.type === 'dnspod'">
            <label class="nginx-acme-label">API ID</label>
            <el-input
              v-model="providerForm.config.apiId"
              size="small"
              placeholder="DNSPod Token ID"
            />
            <label class="nginx-acme-label">API Token</label>
            <el-input
              v-model="providerForm.config.apiToken"
              size="small"
              type="password"
              show-password
              placeholder="DNSPod Token"
            />
            <label class="nginx-acme-label">主域名 Zone（可选）</label>
            <el-input
              v-model="providerForm.config.zone"
              size="small"
              placeholder="例如 example.com（留空时自动匹配）"
            />
          </template>
        </div>
        <div class="nginx-acme-card-foot">
          <el-button type="primary" size="small" :loading="addingProvider" @click="onAddProvider">
            添加 DNS 服务商
          </el-button>
        </div>
      </div>
    </div>
  </el-dialog>

  <!-- 本地 ACME 签发并接管弹窗（支持 HTTP-01 免 DNS 与 DNS-01） -->
  <el-dialog
    v-model="acmeIssueDialogVisible"
    title="本地 ACME 签发并接管"
    width="540px"
    append-to-body
    destroy-on-close
  >
    <div v-if="acmeIssueTarget" class="nginx-acme-issue-body">
      <p class="nginx-acme-intro">
        由 FlashShell 本机直接向 ACME CA 申请新证书并部署到现有 Nginx 路径，远端主机无需安装 certbot。
      </p>
      <div class="nginx-acme-kv">
        <span class="nginx-acme-k">域名</span>
        <span class="nginx-acme-v">{{ listText(acmeIssueTarget.domains?.length ? acmeIssueTarget.domains : acmeIssueTarget.serverNames) }}</span>
        <span class="nginx-acme-k">当前签发者</span>
        <span class="nginx-acme-v">{{ acmeIssueTarget.issuer || '—' }}</span>
        <span class="nginx-acme-k">到期时间</span>
        <span class="nginx-acme-v">{{ formatDate(acmeIssueTarget.notAfter) }}（{{ daysLeftSummary(acmeIssueTarget) }}）</span>
        <span class="nginx-acme-k">证书路径</span>
        <span class="nginx-acme-v mono">{{ acmeIssueTarget.certPath || '—' }}</span>
        <span class="nginx-acme-k">私钥路径</span>
        <span class="nginx-acme-v mono">{{ acmeIssueTarget.keyPath || '—' }}</span>
        <span class="nginx-acme-k">CA 目录</span>
        <span class="nginx-acme-v mono">{{ acmeSettings.caDir }}</span>
      </div>

      <div class="nginx-acme-provider-picker">
        <label class="nginx-acme-label">验证方式</label>
        <el-radio-group v-model="selectedACMEChallenge" size="small">
          <el-radio-button label="http-01" :disabled="!acmeIssueTarget.canIssueAcmeHttp">
            HTTP-01（免 DNS 服务商）
          </el-radio-button>
          <el-radio-button label="dns-01">
            DNS-01（支持通配符）
          </el-radio-button>
        </el-radio-group>
        <p v-if="selectedACMEChallenge === 'http-01'" class="nginx-acme-intro">
          无需配置 DNS 服务商。FlashShell 临时向远端 Nginx 80 端口注入验证规则，CA 验证后立即恢复原配置。要求域名已解析到当前主机且 80 端口公网可达。
        </p>
      </div>

      <div v-if="selectedACMEChallenge === 'dns-01'" class="nginx-acme-provider-picker">
        <label class="nginx-acme-label">DNS 服务商</label>
        <div class="nginx-acme-provider-picker-row">
          <el-select v-model="selectedACMEProviderId" size="small" placeholder="请选择 DNS 服务商" style="flex:1;">
            <el-option
              v-for="p in acmeProviders"
              :key="p.id"
              :label="`${p.name}（${providerTypeLabel(p.type)}）`"
              :value="p.id"
            />
          </el-select>
          <el-button size="small" text type="primary" @click="openACMESettingsFromIssue">管理</el-button>
        </div>
        <p v-if="!acmeProviders.length" class="nginx-acme-warn">
          尚未配置 DNS 服务商，请点击右侧「管理」添加 Cloudflare / 阿里云 DNS / DNSPod，或切换为 HTTP-01。
        </p>
      </div>

      <p class="nginx-acme-warn">
        原证书和私钥（如存在）会先备份，再将新证书与新私钥写入目标路径。部署后执行 nginx -t，通过才会 reload；若配置测试失败将自动回滚。
      </p>
    </div>
    <template #footer>
      <el-button size="small" @click="acmeIssueDialogVisible = false">取消</el-button>
      <el-button
        type="primary"
        size="small"
        :disabled="selectedACMEChallenge === 'dns-01' ? !selectedACMEProviderId : !acmeIssueTarget?.canIssueAcmeHttp"
        @click="confirmIssueACME"
      >
        开始本地签发并部署
      </el-button>
    </template>
  </el-dialog>

  <HostKeyTrustDialog
    v-if="hostKeyDialogVisible"
    v-model="hostKeyDialogVisible"
    :host-key-info="pendingHostKey"
    @trusted="onHostKeyTrusted"
  />
</template>

<script setup>
import { computed, h, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowDown, Loading, Lock, Refresh, WarningFilled } from '@element-plus/icons-vue'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import {
  AddNginxCertACMEDNSProvider,
  DeleteNginxCertACMEDNSProvider,
  DetectNginxCerts,
  GetNginxCertACMESettings,
  GetNginxCertView,
  InstallNginxCertbot,
  IssueNginxCert,
  IssueNginxCertACME,
  RecheckNginxCertCapability,
  RefreshNginxCerts,
  RenewNginxCerts,
  SaveNginxCertACMESettings,
} from '../../wailsjs/go/app/App'
import HostKeyTrustDialog from './shell/HostKeyTrustDialog.vue'
import { parseHostKeyError } from '../utils/hostKey'

const props = defineProps({
  machineId: { type: String, required: true },
  connectionChanged: { type: Boolean, default: false },
  savedConnectionFingerprint: { type: String, default: '' },
})
const emit = defineEmits(['capability'])

const view = ref(null)
const loadingView = ref(true)
const detecting = ref(false)
const refreshing = ref(false)
const renewingAll = ref(false)
const renewingId = ref('')
const issuingId = ref('')
const installingCertbot = ref(false)
const localError = ref('')
const stale = ref(false)
const progress = ref(null)
const renewResult = ref(null)
const issueResult = ref(null)
const activeCertId = ref('')

const hostKeyDialogVisible = ref(false)
const pendingHostKey = ref(null)
const pendingRetry = ref(null)

const ACME_PROD_DIR = 'https://acme-v02.api.letsencrypt.org/directory'
const ACME_STAGING_DIR = 'https://acme-staging-v02.api.letsencrypt.org/directory'

const acmeSettings = ref({
  email: '',
  caDir: ACME_PROD_DIR,
  accountRegistered: false,
  providers: [],
})
const acmeDialogVisible = ref(false)
const savingACMESettings = ref(false)
const addingProvider = ref(false)
const deletingProviderId = ref('')
const acmePreset = ref('prod')
const acmeAccountForm = ref({ email: '', caDir: ACME_PROD_DIR })
const providerForm = ref({
  name: '',
  type: 'cloudflare',
  config: { apiToken: '', zoneId: '', accessKeyId: '', accessKeySecret: '', apiId: '', zone: '' },
})
const acmeIssueDialogVisible = ref(false)
const acmeIssueTarget = ref(null)
const selectedACMEChallenge = ref('http-01')
const selectedACMEProviderId = ref('')
const acmeProviders = computed(() => (Array.isArray(acmeSettings.value?.providers) ? acmeSettings.value.providers : []))

const state = computed(() => {
  const value = view.value?.capability?.state
  return ['present', 'absent', 'unknown'].includes(value) ? value : 'unknown'
})
const certificates = computed(() => {
  const list = view.value?.certificates
  return Array.isArray(list) ? list : []
})
const hasSnapshot = computed(() => Number(view.value?.snapshotTime) > 0 || Number(view.value?.scannedAt) > 0)
const hasCertbot = computed(() => !!view.value?.capability?.hasCertbot)
const canAutoInstallCertbot = computed(() => {
  if (hasCertbot.value) return false
  const privilege = view.value?.capability?.privilege
  return privilege === 'root' || privilege === 'sudo'
})
const thresholdDays = computed(() => Number(view.value?.renewBeforeDays) || 30)
const maxTargets = computed(() => Number(view.value?.maxRenewTargets) || 50)
const busy = computed(() => loadingView.value || detecting.value || refreshing.value || renewingAll.value
  || !!renewingId.value || !!issuingId.value || installingCertbot.value)
const actionsDisabled = computed(() => props.connectionChanged || busy.value)
const installCertbotDisabled = computed(() => props.connectionChanged || busy.value || !canAutoInstallCertbot.value)
const capabilityError = computed(() => (busy.value ? '' : view.value?.capability?.error || ''))

const dueCandidates = computed(() => certificates.value
  .filter((item) => item.renewable && !item.coolingDown && ['expiring', 'expired'].includes(item.state))
  .slice()
  .sort((a, b) => {
    if ((a.notAfter || 0) !== (b.notAfter || 0)) return (a.notAfter || 0) - (b.notAfter || 0)
    return String(a.certPath || '').localeCompare(String(b.certPath || ''))
  }))
const dueCount = computed(() => dueCandidates.value.length)
const expiringSoonCerts = computed(() => certificates.value
  .filter((item) => {
    if (['unreadable', 'dynamic_path', 'unresolved', 'unknown'].includes(item.state)) return false
    if (!Number(item.notAfter)) return false
    const days = Number(item.daysLeft)
    return Number.isFinite(days) && days <= 5
  })
  .slice()
  .sort((a, b) => Number(a.daysLeft) - Number(b.daysLeft)))
const coolingDueCount = computed(() => certificates.value
  .filter((item) => item.renewable && item.coolingDown && ['expiring', 'expired'].includes(item.state))
  .length)

const activeCert = computed(() => {
  const list = certificates.value
  if (activeCertId.value) {
    const matched = list.find((item) => item.id === activeCertId.value)
    if (matched) return matched
  }
  return list[0] || null
})
const copyableCertPath = computed(() => activeCert.value?.certPath || '')

const identityLine = computed(() => {
  const cap = view.value?.capability || {}
  const product = String(cap.binary || '').toLowerCase().includes('openresty') ? 'OpenResty' : 'Nginx'
  const name = cap.version ? `${product} ${cap.version}` : product
  const running = cap.running ? '运行中' : '未运行'
  const privilege = cap.privilege === 'root' ? 'root' : cap.privilege === 'sudo' ? '免密 sudo' : '普通用户'
  const certbot = cap.hasCertbot
    ? `certbot${cap.certbotVersion ? ` ${cap.certbotVersion}` : ''}`
    : (acmeProviders.value.length > 0 ? `本地 ACME (${acmeProviders.value.length} 个 DNS)` : '未安装 certbot')
  return [name, running, privilege, certbot].join(' · ')
})

const scanTimeLabel = computed(() => formatDateTime(view.value?.scannedAt))

const nearestExpiryLabel = computed(() => {
  const rows = certificates.value.filter((item) => Number(item.notAfter) > 0
    && !['unreadable', 'dynamic_path', 'unresolved', 'unknown'].includes(item.state))
  if (!rows.length) return ''
  const min = rows.reduce((best, item) => (Number(item.daysLeft) < Number(best.daysLeft) ? item : best), rows[0])
  const days = Number(min.daysLeft)
  if (!Number.isFinite(days)) return ''
  if (days < 0) return `最近到期：已过期 ${Math.abs(days)} 天`
  if (days === 0) return '最近到期：不足 1 天'
  return `最近到期：${days} 天后`
})

const externalOperationHint = computed(() => {
  const op = view.value?.operation
  if (!op || op === 'idle' || busy.value) return ''
  return `读取缓存时另一处正在执行 ${operationLabel(op)}；若按钮无响应，请稍后手动刷新。`
})

const operationText = computed(() => {
  if (progress.value) return progress.value.message || phaseLabel(progress.value.phase)
  if (refreshing.value) return '正在重新检测 Nginx 并扫描证书…'
  if (renewingAll.value || renewingId.value) return '正在执行证书续期…'
  if (issuingId.value) return '正在签发并部署新证书，可能需要数十秒…'
  if (installingCertbot.value) return '正在主机上安装 certbot，可能需要几分钟…'
  return ''
})
const displayError = computed(() => friendlyError(localError.value) || friendlyError(capabilityError.value))

const lastErrorText = computed(() => {
  const pieces = []
  if (localError.value) pieces.push(String(localError.value.message || localError.value))
  if (view.value?.capability?.error) pieces.push(String(view.value.capability.error))
  if (renewResult.value?.reloadError) pieces.push(String(renewResult.value.reloadError))
  if (renewResult.value?.refreshError) pieces.push(String(renewResult.value.refreshError))
  if (issueResult.value?.reloadError) pieces.push(String(issueResult.value.reloadError))
  if (issueResult.value?.refreshError) pieces.push(String(issueResult.value.refreshError))
  for (const item of renewResult.value?.failed || []) {
    const text = [item.code, item.message].filter(Boolean).join(': ')
    if (text) pieces.push(text)
  }
  return Array.from(new Set(pieces.filter(Boolean))).join('\n\n')
})
const hasAnyError = computed(() => !!lastErrorText.value)

const allOutcomes = computed(() => {
  const result = renewResult.value
  if (!result) return []
  return [...(result.failed || []), ...(result.skipped || []), ...(result.succeeded || [])]
})

const resultSummary = computed(() => {
  const result = renewResult.value
  if (!result) return ''
  const succeeded = result.succeeded || []
  const updated = succeeded.filter((item) => item.result === 'updated').length
  const unchanged = succeeded.filter((item) => item.result === 'unchanged').length
  const pieces = []
  if (updated) pieces.push(`已更新 ${updated}`)
  if (unchanged) pieces.push(`未变化 ${unchanged}`)
  if ((result.failed || []).length) pieces.push(`失败 ${result.failed.length}`)
  if ((result.skipped || []).length) pieces.push(`跳过 ${result.skipped.length}`)
  if (result.reloaded) pieces.push('Nginx 已 reload')
  else if (result.reloadError) pieces.push('未 reload')
  if (result.refreshed) pieces.push('清单已刷新')
  else if (result.refreshError) pieces.push('清单刷新失败')
  return pieces.join(' · ') || '无执行结果'
})

const issueResultSummary = computed(() => {
  const result = issueResult.value
  if (!result) return ''
  const pieces = []
  if (result.issued) pieces.push('已签发并接管')
  if (result.backend === 'acme') {
    pieces.push(result.provider ? `本地 ACME (${result.provider})` : '本地 ACME')
  } else if (result.lineage) {
    pieces.push(result.lineage)
  }
  if (result.reloaded) pieces.push('Nginx 已 reload')
  else if (result.reloadError) pieces.push('Nginx 未 reload')
  if (result.refreshed) pieces.push('清单已刷新')
  else if (result.refreshError) pieces.push('清单刷新失败')
  return pieces.join(' · ') || '无结果'
})

const ERROR_LABELS = {
  nginx_absent: '未检测到 Nginx，功能已隐藏',
  ssh_connect_failed: 'SSH 连接失败，请检查网络、认证或主机密钥',
  nginx_probe_failed: 'Nginx 探测失败，请稍后重试',
  nginx_config_invalid: 'Nginx 配置测试失败，未执行续期',
  nginx_dump_denied: '无法读取 Nginx 配置，请使用 root 或免密 sudo',
  nginx_config_too_large: 'Nginx 生效配置过大，已中止扫描',
  cert_unreadable: '证书文件不可读或格式错误',
  certbot_missing: '主机未安装 certbot，仅支持查看',
  lineage_not_found: '未识别为 certbot 管理的证书，仅支持查看',
  operation_in_progress: '该机器已有 Nginx 证书操作正在进行，请稍候',
  not_privileged: '续期需要 root 或免密 sudo 权限',
  certbot_locked: '主机上已有 certbot 进程在运行，请稍后重试',
  certbot_timeout: 'certbot 执行超时，请刷新清单确认实际状态',
  certbot_failed: 'certbot 续期失败，请查看原始输出',
  nginx_test_failed: 'nginx -t 失败，未执行 reload',
  nginx_reload_failed: 'Nginx reload 失败',
  cancelled: '操作已取消或应用正在退出',
  no_due_certificates: '没有到期的可续期证书',
  force_required: '证书尚未到建议续期时间，强制续期需要确认',
  max_targets_exceeded: '超过单次续期数量上限，请分批操作',
  certificate_not_found: '证书不存在，请刷新清单',
  cert_verify_failed: '续期后无法校验证书指纹',
  operation_timeout: '操作超时，未完成全部步骤',
  nginx_not_running: 'Nginx 未运行，无法使用 nginx 插件完成验证',
  issue_unsupported: '当前证书无法自动签发并接管',
  issue_failed: '签发或接管证书文件失败',
  issue_rollback_failed: '签发后校验失败，且恢复原证书文件失败',
  certbot_install_failed: '自动安装 certbot 失败',
  acme_account_failed: '本地 ACME 账户操作失败',
  acme_dns_failed: 'DNS-01 验证或记录操作失败',
  acme_order_failed: 'ACME 证书订单或签发失败',
  acme_provider_missing: '未配置或未找到 DNS 服务商',
  acme_provider_invalid: 'DNS 服务商配置无效',
  acme_provider_in_use: '该 DNS 服务商正在被已托管证书使用，无法删除',
  acme_ca_invalid: 'ACME CA 目录地址无效',
  unsupported: '当前环境不支持此操作',
  invalid_request: '请求参数无效',
  nginx_cert_state_corrupt: '本地证书状态文件损坏',
}

const PHASE_LABELS = {
  starting: '开始',
  renewing: '正在续期',
  updated: '已更新',
  unchanged: '未变化',
  failed: '失败',
  reloading: '正在 reload Nginx',
  done: '完成',
}

const STATE_LABELS = {
  valid: '正常',
  expiring: '即将到期',
  expired: '已过期',
  unreadable: '不可读取',
  dynamic_path: '动态路径',
  unresolved: '路径未解析',
  unknown: '无法判定',
}

const OUTCOME_LABELS = {
  updated: '已更新',
  unchanged: '未变化',
  failed: '失败',
  skipped: '跳过',
}

function splitError(raw) {
  const text = String(raw?.message || raw || '')
  const match = text.match(/^([a-z][a-z0-9_]*):\s*([\s\S]*)$/)
  if (!match || !Object.prototype.hasOwnProperty.call(ERROR_LABELS, match[1])) {
    return { code: '', message: text }
  }
  return { code: match[1], message: match[2] || ERROR_LABELS[match[1]] }
}
function errorCode(raw) {
  return splitError(raw).code
}
function friendlyError(raw) {
  if (!raw) return ''
  const { code, message } = splitError(raw)
  if (message) return message
  return ERROR_LABELS[code] || String(raw?.message || raw)
}

function operationLabel(op) {
  return { probe: '检测', scan: '扫描', renew: '续期', issue: '签发', install: '安装 certbot' }[op] || op
}
function phaseLabel(phase) {
  return PHASE_LABELS[phase] || phase || '处理中'
}
function stateLabel(value) {
  return STATE_LABELS[value] || value || '未知'
}
function stateTagType(value) {
  if (value === 'valid') return 'success'
  if (value === 'expiring') return 'warning'
  if (value === 'expired') return 'danger'
  return 'info'
}
function outcomeLabel(value) {
  return OUTCOME_LABELS[value] || value || '结果'
}
function outcomeTagType(value) {
  if (value === 'updated') return 'success'
  if (value === 'failed') return 'danger'
  if (value === 'skipped') return 'warning'
  return 'info'
}

function toDate(seconds) {
  const value = Number(seconds)
  if (!Number.isFinite(value) || value <= 0) return null
  return new Date(value * 1000)
}
function pad2(value) {
  return String(value).padStart(2, '0')
}
function formatDate(seconds) {
  const date = toDate(seconds)
  if (!date) return '—'
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`
}
function formatDateTime(seconds) {
  const date = toDate(seconds)
  if (!date) return '—'
  return `${formatDate(seconds)} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`
}
function listText(values) {
  if (!Array.isArray(values) || !values.length) return '—'
  return values.join(', ')
}
function primaryDomain(row) {
  if (!row) return '—'
  if (Array.isArray(row.domains) && row.domains.length) return row.domains[0]
  if (Array.isArray(row.serverNames) && row.serverNames.length) return row.serverNames[0]
  return '—'
}
function daysLeftText(row) {
  if (!row || !Number(row.notAfter)) return '—'
  if (['unreadable', 'dynamic_path', 'unresolved'].includes(row.state)) return '—'
  const days = Number(row.daysLeft)
  return Number.isFinite(days) ? `${days} 天` : '—'
}
function daysClass(row) {
  const days = Number(row?.daysLeft)
  if (!Number.isFinite(days)) return ''
  if (days < 0) return 'is-danger'
  if (row?.state === 'expiring' || days <= 7) return 'is-warning'
  return ''
}
function daysLeftSummary(row) {
  if (!row || !Number(row.notAfter)) return '—'
  const days = Number(row.daysLeft)
  if (!Number.isFinite(days)) return '—'
  if (days < 0) return `已过期 ${Math.abs(days)} 天`
  if (days === 0) return '不足 1 天'
  return `剩余 ${days} 天`
}
function noRenewLabel(row) {
  if (!row) return '不可续期'
  if (row.canIssueAcmeHttp || row.canIssueAcme || row.canIssue) return '待接管'
  if (['unreadable', 'dynamic_path', 'unresolved'].includes(row.state)) return '—'
  return '不可续期'
}
function needsACMEProviderSetup(row) {
  if (!row || row.renewable || row.canIssueAcmeHttp || row.canIssueAcme || row.canIssue) return false
  return row.issueAcmeReason === '未配置本地 ACME DNS 服务商'
}
function providerTypeLabel(type) {
  return {
    cloudflare: 'Cloudflare',
    alidns: '阿里云 DNS',
    dnspod: '腾讯云 DNSPod',
  }[String(type || '').toLowerCase()] || type || '—'
}
function rowActionLabel(row) {
  const due = ['expiring', 'expired'].includes(row?.state)
  if (row?.coolingDown) return due ? '冷却中续期' : '冷却中强制续期'
  return due ? '续期' : '强制续期'
}

function outcomeDomain(outcome) {
  if (Array.isArray(outcome?.domains) && outcome.domains.length) return outcome.domains[0]
  return outcome?.certPath || outcome?.certificateId || '—'
}
function outcomeMessage(outcome) {
  return friendlyError(outcome?.message) || friendlyError(outcome?.code) || '—'
}

function notifyRenewResult(result) {
  if (!result) return
  const failed = (result.failed || []).length
  const succeeded = (result.succeeded || []).length
  const skipped = (result.skipped || []).length
  const warnings = []
  if (failed) warnings.push(`失败 ${failed} 张`)
  if (result.reloadError) warnings.push('Nginx 未完成 reload')
  if (warnings.length) {
    ElMessage.warning(`续期完成，但${warnings.join('；')}，请查看结果`)
  } else if (succeeded > 0) {
    ElMessage.success('续期操作完成，清单已更新')
  } else if (skipped > 0) {
    ElMessage.info('没有执行续期，请查看跳过原因')
  }
}

async function fetchViewQuietly(machineId = props.machineId) {
  try {
    const next = await GetNginxCertView(machineId)
    if (machineId !== props.machineId) return null
    view.value = next || null
    return view.value
  } catch {
    return null
  }
}

async function loadView() {
  const machineId = props.machineId
  if (!machineId) return
  loadingView.value = true
  localError.value = ''
  try {
    const next = await GetNginxCertView(machineId)
    if (machineId !== props.machineId) return
    view.value = next || null
  } catch (error) {
    if (machineId !== props.machineId) return
    localError.value = error?.message || String(error)
  } finally {
    if (machineId === props.machineId) loadingView.value = false
  }
}

function resetForMachine() {
  view.value = null
  loadingView.value = true
  detecting.value = false
  refreshing.value = false
  renewingAll.value = false
  renewingId.value = ''
  issuingId.value = ''
  installingCertbot.value = false
  localError.value = ''
  stale.value = false
  progress.value = null
  renewResult.value = null
  issueResult.value = null
  activeCertId.value = ''
  hostKeyDialogVisible.value = false
  pendingHostKey.value = null
  pendingRetry.value = null
}

function handleHostKeyTrust(error, retry) {
  const info = parseHostKeyError(error)
  if (!info) return false
  pendingHostKey.value = info
  pendingRetry.value = retry
  hostKeyDialogVisible.value = true
  return true
}

async function onHostKeyTrusted() {
  const retry = pendingRetry.value
  pendingRetry.value = null
  pendingHostKey.value = null
  hostKeyDialogVisible.value = false
  if (!retry) return
  try {
    await retry()
  } catch (error) {
    ElMessage.error('重试失败: ' + friendlyError(error))
  }
}

async function doDetect() {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged || busy.value) return
  localError.value = ''
  stale.value = false
  progress.value = null
  detecting.value = true
  try {
    const next = await DetectNginxCerts(machineId)
    if (machineId !== props.machineId) return
    view.value = next || null
    if (next?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else if (next?.capability?.state === 'present') {
      ElMessage.success('已检测到 Nginx')
    }
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, doDetect)) return
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    if (errorCode(error) === 'nginx_absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('检测失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) detecting.value = false
  }
}

async function doRefresh() {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged || busy.value) return
  localError.value = ''
  progress.value = null
  refreshing.value = true
  try {
    const next = await RefreshNginxCerts(machineId)
    if (machineId !== props.machineId) return
    view.value = next || null
    stale.value = false
    if (next?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else if (next) {
      ElMessage.success('扫描完成')
    }
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, doRefresh)) return
    if (errorCode(error) === 'nginx_absent') {
      await fetchViewQuietly(machineId)
      stale.value = false
      ElMessage.success('未检测到 Nginx，功能已隐藏')
      return
    }
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    stale.value = !!view.value?.snapshotTime
    ElMessage.error('刷新失败: ' + friendlyError(error))
  } finally {
    if (machineId === props.machineId) {
      refreshing.value = false
      progress.value = null
    }
  }
}

async function recheckNginxCert() {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged || busy.value) return
  localError.value = ''
  stale.value = false
  progress.value = null
  detecting.value = true
  try {
    const capability = await RecheckNginxCertCapability(machineId)
    if (machineId !== props.machineId) return
    const next = await fetchViewQuietly(machineId)
    if (capability?.state === 'absent' || next?.capability?.state === 'absent') {
      ElMessage.info('仍未检测到 Nginx')
    } else if (next?.capability?.state === 'present') {
      ElMessage.success('已检测到 Nginx，已恢复显示')
    }
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, recheckNginxCert)) return
    localError.value = error?.message || String(error)
    const next = await fetchViewQuietly(machineId)
    if (next?.capability?.state === 'absent') {
      ElMessage.info('仍未检测到 Nginx')
    } else if (couldBeAbsentError(error)) {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('重新检测失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) detecting.value = false
  }
}

function couldBeAbsentError(error) {
  return errorCode(error) === 'nginx_absent'
}

function buildSingleConfirmNode(row, force) {
  const gridStyle = 'display:grid;grid-template-columns:84px minmax(0,1fr);gap:5px 8px;font-size:12px;line-height:1.5;'
  const labelStyle = 'color:var(--el-text-color-secondary);'
  const valueStyle = 'word-break:break-word;'
  const domains = Array.isArray(row.domains) && row.domains.length ? row.domains.join(', ') : primaryDomain(row)
  const isACME = row.backend === 'acme'
  const children = [
    h('p', { style: 'margin:0 0 10px;line-height:1.5;' }, force
      ? '该证书尚未到建议续期时间。继续将立即向 CA 强制申请续期。'
      : (isACME ? '将通过本地 ACME + DNS-01 续期以下证书并部署到原路径：' : '将使用主机上的 certbot 续期以下证书：')),
    h('div', { style: gridStyle }, [
      h('span', { style: labelStyle }, '域名'),
      h('span', { style: valueStyle }, domains),
      h('span', { style: labelStyle }, '证书路径'),
      h('span', { style: `${valueStyle}font-family:var(--app-mono-font,monospace);` }, row.certPath || '—'),
      h('span', { style: labelStyle }, '到期时间'),
      h('span', { style: valueStyle }, `${formatDate(row.notAfter)}（${daysLeftSummary(row)}）`),
      h('span', { style: labelStyle }, isACME ? '续期方式' : 'certbot lineage'),
      h('span', { style: valueStyle }, isACME ? `本地 ACME · ${row.acmeProviderName || '—'}` : (row.lineage || '—')),
    ]),
  ]
  if (force) {
    children.push(h('p', { style: 'margin:10px 0 0;color:var(--el-color-warning);line-height:1.5;' },
      '强制续期可能触发 CA 频率限制；请确认当前确需立即续期。'))
  }
  if (row.coolingDown) {
    children.push(h('p', { style: 'margin:10px 0 0;color:var(--el-color-danger);line-height:1.5;' },
      `该证书处于 12 小时失败冷却中。上次失败：${friendlyError(row.lastAttemptError) || '未知错误'}`))
  }
  children.push(h('p', { style: 'margin:10px 0 0;color:var(--el-text-color-secondary);line-height:1.5;' },
    '证书更新且 nginx -t 通过后才会 reload Nginx；失败不会 reload。'))
  return h('div', null, children)
}

function buildBatchConfirmNode(list, limit) {
  const rows = list.slice(0, limit).map((row, idx) => h('div', {
    key: row.id,
    style: 'padding:7px 0;border-top:1px solid var(--el-border-color-lighter);',
  }, [
    h('div', { style: 'font-size:12px;font-weight:600;word-break:break-word;' }, `${idx + 1}. ${primaryDomain(row)}`),
    h('div', { style: 'font-size:11px;line-height:1.5;color:var(--el-text-color-secondary);word-break:break-all;margin-top:2px;' },
      `${row.certPath || '—'} · 到期 ${formatDate(row.notAfter)} · ${row.backend === 'acme' ? `本地 ACME (${row.acmeProviderName || '—'})` : `certbot ${row.lineage || '—'}`}`),
  ]))
  const children = [
    h('p', { style: 'margin:0 0 6px;line-height:1.5;' }, list.length > limit
      ? `共有 ${list.length} 张到期证书；单次最多处理 ${limit} 张，以下列出前 ${limit} 张，其余请在本次完成后再次操作。`
      : `将续期以下 ${list.length} 张到期证书：`),
    h('div', { style: 'max-height:300px;overflow:auto;padding-right:4px;' }, rows),
    h('p', { style: 'margin:10px 0 0;color:var(--el-text-color-secondary);line-height:1.5;' },
      '逐张执行续期；证书更新且 nginx -t 通过后才会 reload Nginx。'),
  ]
  return h('div', null, children)
}

async function onRenewDue() {
  if (props.connectionChanged || busy.value) return
  const list = dueCandidates.value
  if (!list.length) {
    ElMessage.info('没有到期的证书')
    return
  }
  try {
    await ElMessageBox.confirm(buildBatchConfirmNode(list, maxTargets.value), '确认续期到期证书', {
      confirmButtonText: list.length > maxTargets.value ? `续期前 ${maxTargets.value} 张` : `确认续期 (${list.length})`,
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  await runRenew({ certIds: [], force: false })
}

async function onRowRenew(row) {
  if (props.connectionChanged || busy.value || !row?.renewable) return
  const due = ['expiring', 'expired'].includes(row.state)
  const force = !due
  try {
    await ElMessageBox.confirm(buildSingleConfirmNode(row, force), force ? '确认强制续期' : '确认续期证书', {
      confirmButtonText: force ? '确认强制续期' : '确认续期',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  if (row.coolingDown) {
    try {
      await ElMessageBox.confirm(
        '该证书处于 12 小时失败冷却中。继续将再次向 CA 发起请求，确认仍要续期吗？',
        '冷却中再次确认',
        { confirmButtonText: '仍要续期', cancelButtonText: '取消', type: 'warning' },
      )
    } catch {
      return
    }
  }
  await runRenew({ certIds: [row.id], force }, { certId: row.id })
}

function buildInstallConfirmNode() {
  return h('div', null, [
    h('p', { style: 'margin:0 0 10px;line-height:1.5;' },
      '将在主机上通过系统包管理器自动安装 certbot（以及 Nginx 插件）。支持 apt-get / dnf / yum / snap，可能需要联网并修改主机软件包。'),
    h('p', { style: 'margin:0 0 10px;color:var(--el-text-color-secondary);line-height:1.5;' },
      '首次安装时，certbot 软件包可能会自带系统定时续期任务；这不是 FlashShell 创建的后台任务。FlashShell 自身不会自动续期。'),
    h('p', { style: 'margin:0;color:var(--el-color-warning);line-height:1.5;' },
      '安装需要 root 或免密 sudo 权限。是否继续？'),
  ])
}

async function onInstallCertbot() {
  if (props.connectionChanged || busy.value || !canAutoInstallCertbot.value) return
  try {
    await ElMessageBox.confirm(buildInstallConfirmNode(), '自动安装 certbot', {
      confirmButtonText: '安装 certbot',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  await runInstallCertbot()
}

async function runInstallCertbot() {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged) return
  localError.value = ''
  stale.value = false
  progress.value = null
  installingCertbot.value = true
  try {
    const result = await InstallNginxCertbot(machineId)
    if (machineId !== props.machineId) return
    await fetchViewQuietly(machineId)
    if (result?.refreshError) {
      localError.value = result.refreshError
      ElMessage.warning('certbot 已就绪，但证书清单刷新失败，请稍后手动刷新')
    } else if (result?.nginxPluginMissing) {
      ElMessage.warning(result.message || 'certbot 已安装，但 Nginx 插件未安装')
    } else if (result?.installed) {
      ElMessage.success('certbot 已安装，已刷新证书清单')
    } else if (result?.alreadyInstalled) {
      ElMessage.info('主机已安装 certbot，已刷新证书清单')
    }
    stale.value = !!result?.refreshError
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, runInstallCertbot)) return
    if (errorCode(error) === 'nginx_absent') {
      await fetchViewQuietly(machineId)
      ElMessage.success('未检测到 Nginx，功能已隐藏')
      return
    }
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('安装 certbot 失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) {
      installingCertbot.value = false
      progress.value = null
    }
  }
}

function buildIssueConfirmNode(row) {
  const gridStyle = 'display:grid;grid-template-columns:84px minmax(0,1fr);gap:5px 8px;font-size:12px;line-height:1.5;'
  const labelStyle = 'color:var(--el-text-color-secondary);'
  const valueStyle = 'word-break:break-word;'
  const domains = Array.isArray(row.domains) && row.domains.length ? row.domains.join(', ') : primaryDomain(row)
  return h('div', null, [
    h('p', { style: 'margin:0 0 10px;line-height:1.5;' },
      '当前证书不是由 certbot 管理的，无法直接续期。将调用主机 certbot 向 ACME CA（通常为 Let\'s Encrypt）签发一张覆盖以下域名的新证书，并接管 Nginx 当前引用的证书文件。'),
    h('div', { style: gridStyle }, [
      h('span', { style: labelStyle }, '域名'),
      h('span', { style: valueStyle }, domains),
      h('span', { style: labelStyle }, '当前签发者'),
      h('span', { style: valueStyle }, row.issuer || '—'),
      h('span', { style: labelStyle }, '到期时间'),
      h('span', { style: valueStyle }, `${formatDate(row.notAfter)}（${daysLeftSummary(row)}）`),
      h('span', { style: labelStyle }, '证书路径'),
      h('span', { style: `${valueStyle}font-family:var(--app-mono-font,monospace);` }, row.certPath || '—'),
      h('span', { style: labelStyle }, '私钥路径'),
      h('span', { style: `${valueStyle}font-family:var(--app-mono-font,monospace);` }, row.keyPath || '—'),
    ]),
    h('p', { style: 'margin:10px 0 0;color:var(--el-color-warning);line-height:1.5;' },
      '此操作会切换证书颁发机构，并通过 certbot 注册 ACME 账号（不提供邮箱）。域名必须解析到当前主机，且 80/443 可达。'),
    h('p', { style: 'margin:10px 0 0;color:var(--el-color-danger);line-height:1.5;' },
      'Nginx 配置保持不变：当前证书和私钥会先备份，再在原路径建立指向 certbot 的符号链接。签发后执行 nginx -t，通过才会 reload；测试失败会恢复原文件。'),
    h('p', { style: 'margin:10px 0 0;color:var(--el-text-color-secondary);line-height:1.5;' },
      '签发过程会临时修改 Nginx 配置以完成 HTTP-01 验证，结束后会恢复原配置。'),
  ])
}

async function loadACMESettings() {
  try {
    const next = await GetNginxCertACMESettings()
    if (!next) return
    acmeSettings.value = next
    const caDir = next.caDir || ACME_PROD_DIR
    acmeAccountForm.value = { email: next.email || '', caDir }
    if (caDir === ACME_PROD_DIR) acmePreset.value = 'prod'
    else if (caDir === ACME_STAGING_DIR) acmePreset.value = 'staging'
    else acmePreset.value = 'custom'
  } catch {
    /* 锁定态等场景静默跳过 */
  }
}

async function openACMESettings() {
  await loadACMESettings()
  acmeDialogVisible.value = true
}

function openACMESettingsFromIssue() {
  acmeIssueDialogVisible.value = false
  openACMESettings()
}

function onACMEPresetChange(val) {
  if (val === 'prod') acmeAccountForm.value.caDir = ACME_PROD_DIR
  else if (val === 'staging') acmeAccountForm.value.caDir = ACME_STAGING_DIR
}

function onProviderTypeChange() {
  providerForm.value.config = { apiToken: '', zoneId: '', accessKeyId: '', accessKeySecret: '', apiId: '', zone: '' }
}

async function saveACMESettings() {
  if (savingACMESettings.value) return
  savingACMESettings.value = true
  try {
    const next = await SaveNginxCertACMESettings({
      email: acmeAccountForm.value.email,
      caDir: acmeAccountForm.value.caDir,
    })
    if (next) acmeSettings.value = next
    ElMessage.success('ACME 账户设置已保存')
  } catch (error) {
    ElMessage.error('保存失败: ' + friendlyError(error))
  } finally {
    savingACMESettings.value = false
  }
}

async function onAddProvider() {
  if (addingProvider.value) return
  const { name, type, config } = providerForm.value
  const payload = {}
  if (type === 'cloudflare') {
    payload.apiToken = config.apiToken
    if (config.zoneId) payload.zoneId = config.zoneId
  } else if (type === 'alidns') {
    payload.accessKeyId = config.accessKeyId
    payload.accessKeySecret = config.accessKeySecret
    if (config.zone) payload.zone = config.zone
  } else if (type === 'dnspod') {
    payload.apiId = config.apiId
    payload.apiToken = config.apiToken
    if (config.zone) payload.zone = config.zone
  }
  addingProvider.value = true
  try {
    await AddNginxCertACMEDNSProvider({ name, type, config: payload })
    providerForm.value.name = ''
    onProviderTypeChange()
    await loadACMESettings()
    await fetchViewQuietly(props.machineId)
    ElMessage.success('DNS 服务商已添加')
  } catch (error) {
    ElMessage.error('添加失败: ' + friendlyError(error))
  } finally {
    addingProvider.value = false
  }
}

async function onDeleteProvider(provider) {
  if (!provider?.id || deletingProviderId.value) return
  try {
    await ElMessageBox.confirm(`确认删除 DNS 服务商「${provider.name}」？`, '删除 DNS 服务商', {
      confirmButtonText: '删除',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  deletingProviderId.value = provider.id
  try {
    await DeleteNginxCertACMEDNSProvider(provider.id)
    await loadACMESettings()
    await fetchViewQuietly(props.machineId)
    ElMessage.success('DNS 服务商已删除')
  } catch (error) {
    ElMessage.error('删除失败: ' + friendlyError(error))
  } finally {
    deletingProviderId.value = ''
  }
}

async function onRowIssueACME(row) {
  if (props.connectionChanged || busy.value || (!row?.canIssueAcmeHttp && !row?.canIssueAcme)) return
  await loadACMESettings()
  acmeIssueTarget.value = row
  selectedACMEProviderId.value = acmeProviders.value[0]?.id || ''
  if (row.canIssueAcmeHttp && !acmeProviders.value.length) {
    selectedACMEChallenge.value = 'http-01'
  } else if (row.canIssueAcmeHttp) {
    selectedACMEChallenge.value = 'http-01'
  } else {
    selectedACMEChallenge.value = 'dns-01'
  }
  acmeIssueDialogVisible.value = true
}

async function confirmIssueACME() {
  const row = acmeIssueTarget.value
  const challenge = selectedACMEChallenge.value || 'http-01'
  const providerId = challenge === 'dns-01' ? selectedACMEProviderId.value : ''
  if (!row) return
  if (challenge === 'dns-01' && !providerId) return
  acmeIssueDialogVisible.value = false
  await runIssueACME(row, challenge, providerId)
}

async function runIssueACME(row, challenge, providerId) {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged || !row?.id) return
  if (challenge === 'dns-01' && !providerId) return
  localError.value = ''
  stale.value = false
  progress.value = null
  issueResult.value = null
  renewResult.value = null
  issuingId.value = row.id
  try {
    const result = await IssueNginxCertACME(machineId, { machineId, certId: row.id, challenge, providerId })
    if (machineId !== props.machineId) return
    issueResult.value = result || null
    await fetchViewQuietly(machineId)
    await loadACMESettings()
    if (view.value?.capability?.state === 'absent') {
      ElMessage.info('未检测到 Nginx')
    } else if (result?.reloadError) {
      ElMessage.warning('本地 ACME 证书已签发并部署，但 Nginx reload 未完成，请查看结果')
    } else if (result?.refreshError) {
      ElMessage.warning('本地 ACME 证书已签发并部署，但清单刷新失败，请稍后手动刷新')
    } else {
      ElMessage.success('本地 ACME 证书已签发并部署，Nginx 已 reload')
    }
    if (result?.reloadError) localError.value = result.reloadError
    else if (result?.refreshError) localError.value = result.refreshError
    stale.value = result ? result.refreshed === false : false
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, () => runIssueACME(row, challenge, providerId))) return
    if (errorCode(error) === 'nginx_absent') {
      await fetchViewQuietly(machineId)
      ElMessage.success('未检测到 Nginx，功能已隐藏')
      return
    }
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('本地 ACME 签发失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) {
      issuingId.value = ''
      progress.value = null
    }
  }
}

async function onRowIssue(row) {
  if (props.connectionChanged || busy.value || !row?.canIssue) return
  try {
    await ElMessageBox.confirm(buildIssueConfirmNode(row), '签发新证书并接管', {
      confirmButtonText: '签发并接管',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  await runIssue(row)
}

async function runIssue(row) {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged || !row?.id) return
  localError.value = ''
  stale.value = false
  progress.value = null
  issueResult.value = null
  renewResult.value = null
  issuingId.value = row.id
  try {
    const result = await IssueNginxCert(machineId, { machineId, certId: row.id })
    if (machineId !== props.machineId) return
    issueResult.value = result || null
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.info('未检测到 Nginx')
    } else if (result?.reloadError) {
      ElMessage.warning('证书已签发并接管，但 Nginx reload 未完成，请查看结果')
    } else if (result?.refreshError) {
      ElMessage.warning('证书已签发并接管，但清单刷新失败，请稍后手动刷新')
    } else {
      ElMessage.success('证书已签发并接管，Nginx 已 reload')
    }
    if (result?.reloadError) localError.value = result.reloadError
    else if (result?.refreshError) localError.value = result.refreshError
    stale.value = result ? result.refreshed === false : false
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, () => runIssue(row))) return
    if (errorCode(error) === 'nginx_absent') {
      await fetchViewQuietly(machineId)
      ElMessage.success('未检测到 Nginx，功能已隐藏')
      return
    }
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('签发失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) {
      issuingId.value = ''
      progress.value = null
    }
  }
}

async function runRenew(request, { certId = '' } = {}) {
  const machineId = props.machineId
  if (!machineId || props.connectionChanged) return
  localError.value = ''
  stale.value = false
  progress.value = null
  renewResult.value = null
  issueResult.value = null
  if (certId) renewingId.value = certId
  else renewingAll.value = true
  try {
    const result = await RenewNginxCerts(machineId, { machineId, ...request })
    if (machineId !== props.machineId) return
    renewResult.value = result || null
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      notifyRenewResult(result)
    }
    if (result?.reloadError) localError.value = result.reloadError
    else if (result?.refreshError) localError.value = result.refreshError
    stale.value = result ? result.refreshed === false : false
  } catch (error) {
    if (machineId !== props.machineId) return
    if (handleHostKeyTrust(error, () => runRenew(request, { certId }))) return
    if (errorCode(error) === 'nginx_absent') {
      await fetchViewQuietly(machineId)
      ElMessage.success('未检测到 Nginx，功能已隐藏')
      return
    }
    localError.value = error?.message || String(error)
    await fetchViewQuietly(machineId)
    if (view.value?.capability?.state === 'absent') {
      ElMessage.success('未检测到 Nginx，功能已隐藏')
    } else {
      ElMessage.error('续期失败: ' + friendlyError(error))
    }
  } finally {
    if (machineId === props.machineId) {
      renewingAll.value = false
      renewingId.value = ''
      progress.value = null
    }
  }
}

function onExpandChange(row, expandedRows) {
  const expanded = Array.isArray(expandedRows) ? expandedRows : []
  if (!expanded.length) {
    activeCertId.value = ''
    return
  }
  activeCertId.value = expanded[expanded.length - 1]?.id || row?.id || ''
}

function fallbackCopyText(text) {
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', '')
  textarea.style.position = 'fixed'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  const ok = document.execCommand('copy')
  document.body.removeChild(textarea)
  return ok
}

async function copyText(text) {
  if (!text) return
  try {
    let copied = false
    if (navigator?.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text)
        copied = true
      } catch {
        copied = false
      }
    }
    if (!copied) copied = fallbackCopyText(text)
    if (!copied) throw new Error('复制命令未成功')
    ElMessage.success('已复制证书路径')
  } catch (error) {
    ElMessage.error('复制失败: ' + (error?.message || error))
  }
}

async function showLastError() {
  const text = lastErrorText.value
  if (!text) {
    ElMessage.info('暂无错误记录')
    return
  }
  await ElMessageBox.alert(
    h('pre', {
      style: 'margin:0;max-height:420px;overflow:auto;white-space:pre-wrap;word-break:break-word;font-family:var(--app-mono-font,monospace);font-size:12px;line-height:1.5;',
    }, text),
    '最近一次错误',
    { confirmButtonText: '关闭' },
  ).catch(() => {})
}

async function onMoreCommand(command) {
  if (command === 'rescan') {
    await doRefresh()
  } else if (command === 'copy-path') {
    await copyText(copyableCertPath.value)
  } else if (command === 'show-error') {
    await showLastError()
  }
}

let offProgress = null
function onProgress(payload) {
  if (!payload || payload.machineId !== props.machineId) return
  if (state.value !== 'present') return
  progress.value = payload
}
function startProgressListener() {
  if (offProgress) return
  offProgress = EventsOn('nginx-cert:progress', onProgress)
}
function stopProgressListener() {
  if (offProgress) {
    try { offProgress() } catch { /* ignore */ }
    offProgress = null
  }
  progress.value = null
}

watch(() => props.machineId, (machineId) => {
  resetForMachine()
  if (machineId) loadView()
}, { immediate: true })

watch(() => props.savedConnectionFingerprint, (next, previous) => {
  if (next && previous && next !== previous) loadView()
})

watch(state, (value) => {
  emit('capability', value)
  if (value === 'present') {
    startProgressListener()
    loadACMESettings()
  } else {
    stopProgressListener()
    if (value === 'absent') renewResult.value = null
  }
}, { immediate: true })

onBeforeUnmount(() => {
  stopProgressListener()
})

defineExpose({ recheckNginxCert })
</script>

<style scoped>
.nginx-cert-head {
  flex-wrap: wrap;
  row-gap: 6px;
}

.nginx-cert-head-note {
  margin-left: -2px;
  font-size: 11px;
  font-weight: 400;
  color: var(--app-text-muted);
}

.nginx-cert-head-warning {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  color: var(--el-color-danger);
  cursor: help;
  font-size: 16px;
}

.nginx-cert-head-warning:hover {
  color: var(--el-color-danger-light-3, var(--el-color-danger));
}

.nginx-cert-warning-tip {
  max-width: 320px;
  font-size: 12px;
  line-height: 1.5;
}

.nginx-cert-warning-tip-title {
  margin-bottom: 4px;
  font-weight: 600;
}

.nginx-cert-warning-tip-row {
  word-break: break-word;
}

.nginx-cert-warning-tip-more {
  margin-top: 4px;
  opacity: 0.85;
}

.nginx-cert-head-actions {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: nowrap;
}

.nginx-cert-head-actions .el-button {
  padding: 4px 9px;
}

.nginx-cert-install-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 14px;
  margin-top: 10px;
  padding: 9px 11px;
  border: 1px solid color-mix(in srgb, var(--el-color-warning) 38%, transparent);
  border-radius: 10px;
  background: color-mix(in srgb, var(--el-color-warning) 9%, transparent);
}

.nginx-cert-install-copy {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  flex: 1 1 320px;
  min-width: 0;
}

.nginx-cert-install-copy > .el-icon {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--el-color-warning);
  font-size: 15px;
}

.nginx-cert-install-copy > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.nginx-cert-install-copy strong {
  font-size: 12px;
  font-weight: 600;
  color: var(--app-text);
}

.nginx-cert-install-copy span {
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--app-text-muted);
  word-break: break-word;
}

.nginx-cert-unknown {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
}

.nginx-cert-unknown-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 200px;
  flex: 1 1 240px;
}

.nginx-cert-unknown-copy strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--app-text);
}

.nginx-cert-unknown-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

.nginx-cert-notice {
  margin: 0 0 10px;
  padding: 7px 10px;
  border: 1px solid color-mix(in srgb, var(--el-color-warning) 35%, transparent);
  border-radius: 8px;
  background: color-mix(in srgb, var(--el-color-warning) 11%, transparent);
  color: color-mix(in srgb, var(--el-color-warning) 78%, var(--app-text));
  font-size: 12px;
  line-height: 1.5;
}

.nginx-cert-unknown .nginx-cert-notice {
  margin: 0;
  flex-basis: 100%;
}

.nginx-cert-inline-error,
.nginx-cert-result-error {
  margin: 0;
  padding: 7px 10px;
  border: 1px solid color-mix(in srgb, var(--el-color-danger) 30%, transparent);
  border-radius: 8px;
  background: color-mix(in srgb, var(--el-color-danger) 8%, transparent);
  color: var(--el-color-danger);
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
}

.nginx-cert-inline-error {
  flex-basis: 100%;
}

.nginx-cert-summary {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid color-mix(in srgb, var(--app-border) 72%, transparent);
  border-radius: 10px;
  background: color-mix(in srgb, var(--app-inset-bg) 84%, transparent);
}

.nginx-cert-summary-main {
  min-width: 0;
}

.nginx-cert-summary-title {
  font-size: 13px;
  font-weight: 600;
  line-height: 1.45;
  color: var(--app-text);
  word-break: break-word;
}

.nginx-cert-summary-sub {
  margin-top: 4px;
  font-size: 11px;
  line-height: 1.45;
  color: var(--app-text-muted);
}

.nginx-cert-summary-side {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 3px;
  flex-shrink: 0;
  font-size: 12px;
  white-space: nowrap;
}

.nginx-cert-expiry {
  color: var(--app-accent-color);
  font-weight: 600;
}

.nginx-cert-threshold {
  color: var(--app-text-muted);
  font-size: 11px;
}

.nginx-cert-alert {
  margin-top: 10px;
}

.nginx-cert-alert :deep(.el-alert__content) {
  font-size: 12px;
}

.nginx-cert-alert :deep(.el-alert__title) {
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.5;
}

.nginx-cert-operation,
.nginx-cert-progress {
  margin-top: 10px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--app-text-muted);
}

.nginx-cert-progress {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--app-accent-color);
}

.nginx-cert-progress .el-icon {
  animation: nginx-cert-spin 1s linear infinite;
}

@keyframes nginx-cert-spin {
  to { transform: rotate(360deg); }
}

.nginx-cert-empty {
  margin-top: 12px;
  padding: 18px 12px;
  border: 1px dashed color-mix(in srgb, var(--app-border) 80%, transparent);
  border-radius: 10px;
  text-align: center;
  font-size: 12px;
  color: var(--app-text-muted);
}

.nginx-cert-table {
  margin-top: 12px;
  border-radius: 10px;
  overflow: hidden;
  --el-table-bg-color: transparent;
  --el-table-tr-bg-color: transparent;
  --el-table-header-bg-color: color-mix(in srgb, var(--app-inset-bg) 86%, transparent);
  --el-table-row-hover-bg-color: color-mix(in srgb, var(--app-accent-color) 7%, transparent);
  --el-table-border-color: color-mix(in srgb, var(--app-border) 65%, transparent);
}

.nginx-cert-table.is-stale {
  opacity: 0.62;
}

.nginx-cert-table :deep(.el-table__inner-wrapper) {
  font-size: 12px;
}

.nginx-cert-table :deep(th.el-table__cell) {
  font-size: 11px;
  font-weight: 600;
  color: var(--app-text-muted);
}

.nginx-cert-table :deep(.el-table__cell) {
  padding-top: 6px;
  padding-bottom: 6px;
}

.nginx-cert-table :deep(.el-button.is-text) {
  padding: 3px 4px;
  height: auto;
}

.nginx-cert-table :deep(.el-table__expanded-cell) {
  padding: 10px 14px 12px 48px;
  background: color-mix(in srgb, var(--app-inset-bg) 62%, transparent);
}

.nginx-cert-domain {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
  color: var(--app-text);
}

.nginx-cert-nowrap {
  white-space: nowrap;
}

.nginx-cert-nowrap.is-warning {
  color: var(--el-color-warning);
  font-weight: 600;
}

.nginx-cert-nowrap.is-danger {
  color: var(--el-color-danger);
  font-weight: 600;
}

.nginx-cert-backend {
  font-size: 12px;
  color: var(--app-text);
}

.nginx-cert-backend.is-muted,
.nginx-cert-no-action {
  color: var(--app-text-muted);
}

.nginx-cert-detail {
  display: grid;
  gap: 5px;
  max-width: 100%;
}

.nginx-cert-detail-row {
  display: grid;
  grid-template-columns: 104px minmax(0, 1fr);
  gap: 8px;
  font-size: 12px;
  line-height: 1.5;
}

.nginx-cert-dt {
  color: var(--app-text-muted);
}

.nginx-cert-dd {
  color: var(--app-text);
  word-break: break-word;
}

.nginx-cert-dd.mono {
  font-family: var(--app-mono-font, monospace);
  font-size: 11px;
  word-break: break-all;
}

.nginx-cert-fail-text {
  color: var(--el-color-danger);
}

.nginx-cert-truncated,
.nginx-cert-stale-note {
  margin-top: 8px;
  font-size: 11px;
  line-height: 1.5;
  color: var(--app-text-muted);
}

.nginx-cert-footer {
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px solid color-mix(in srgb, var(--app-border) 62%, transparent);
}

.nginx-cert-footer-main {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.nginx-cert-disclaimer {
  margin: 8px 0 0;
  font-size: 11px;
  line-height: 1.55;
  color: var(--app-text-muted);
}

.nginx-cert-result {
  margin-top: 12px;
  padding: 10px 12px;
  border: 1px solid color-mix(in srgb, var(--app-border) 72%, transparent);
  border-radius: 10px;
  background: color-mix(in srgb, var(--app-inset-bg) 70%, transparent);
}

.nginx-cert-result-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 12px;
}

.nginx-cert-result-summary {
  color: var(--app-text-muted);
  font-size: 11px;
}

.nginx-cert-result-close {
  margin-left: auto;
}

.nginx-cert-result-error {
  margin-top: 6px;
}

.nginx-cert-issue-backup {
  margin-top: 8px;
  font-size: 11px;
  line-height: 1.6;
  color: var(--app-text-muted);
  word-break: break-all;
}

.nginx-cert-issue-backup .mono {
  font-family: var(--app-mono-font, monospace);
  color: var(--app-text);
}

.nginx-cert-outcome-list {
  list-style: none;
  margin: 8px 0 0;
  padding: 0;
  display: grid;
  gap: 7px;
  max-height: 260px;
  overflow: auto;
}

.nginx-cert-outcome {
  display: flex;
  align-items: flex-start;
  flex-wrap: wrap;
  gap: 6px 8px;
  padding-top: 7px;
  border-top: 1px solid color-mix(in srgb, var(--app-border) 55%, transparent);
  font-size: 12px;
  line-height: 1.5;
}

.nginx-cert-outcome-domain {
  font-weight: 600;
  color: var(--app-text);
  word-break: break-word;
}

.nginx-cert-outcome-message {
  flex: 1 1 200px;
  min-width: 0;
  color: var(--app-text-muted);
  word-break: break-word;
}

.nginx-cert-outcome-details {
  flex-basis: 100%;
  font-size: 11px;
  color: var(--app-text-muted);
}

.nginx-cert-outcome-details summary {
  cursor: pointer;
  user-select: none;
}

.nginx-cert-outcome-details pre {
  margin: 6px 0 0;
  padding: 7px 8px;
  max-height: 180px;
  overflow: auto;
  border-radius: 6px;
  background: color-mix(in srgb, var(--app-bg) 72%, #000 28%);
  color: var(--app-text);
  font-family: var(--app-mono-font, monospace);
  font-size: 11px;
  line-height: 1.45;
  white-space: pre-wrap;
  word-break: break-word;
}

.nginx-cert-section.is-compact {
  padding-top: 12px;
  padding-bottom: 12px;
}

.nginx-cert-section.is-compact .nginx-cert-head {
  margin-bottom: 8px;
}

.nginx-cert-acme-count {
  margin-left: 3px;
  font-size: 11px;
  opacity: 0.78;
}

.nginx-cert-install-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.nginx-cert-row-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 2px;
}

.nginx-acme-dialog {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.nginx-acme-intro {
  margin: 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--el-text-color-secondary);
}

.nginx-acme-card {
  padding: 12px;
  border-radius: 8px;
  border: 1px solid var(--el-border-color-lighter);
  background: var(--el-fill-color-blank);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.nginx-acme-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
}

.nginx-acme-muted {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}

.nginx-acme-form-grid {
  display: grid;
  grid-template-columns: 118px minmax(0, 1fr);
  align-items: center;
  gap: 8px 10px;
}

.nginx-acme-label {
  font-size: 12px;
  color: var(--el-text-color-regular);
}

.nginx-acme-card-foot {
  display: flex;
  justify-content: flex-end;
}

.nginx-acme-empty {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  padding: 4px 0;
}

.nginx-acme-provider-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.nginx-acme-provider-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border-radius: 6px;
  background: var(--el-fill-color-light);
}

.nginx-acme-provider-info {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.nginx-acme-provider-name {
  font-size: 12px;
  font-weight: 600;
  word-break: break-word;
}

.nginx-acme-issue-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.nginx-acme-kv {
  display: grid;
  grid-template-columns: 80px minmax(0, 1fr);
  gap: 5px 10px;
  font-size: 12px;
  line-height: 1.5;
}

.nginx-acme-k {
  color: var(--el-text-color-secondary);
}

.nginx-acme-v {
  word-break: break-all;
}

.nginx-acme-v.mono {
  font-family: var(--app-mono-font, monospace);
}

.nginx-acme-provider-picker {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.nginx-acme-provider-picker-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.nginx-acme-warn {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-warning);
}
</style>
