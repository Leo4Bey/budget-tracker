let txType = "EXPENSE";
let recType = "EXPENSE";
let currentUserId = "";
let selectedDate = new Date();
let pickerYear = selectedDate.getFullYear();
let spotlightTimer = null;

const TURKISH_MONTHS = [
  "Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran",
  "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"
];

const EXPENSE_CATEGORIES = [
  "Market & Gıda",
  "Fatura & Abonelik",
  "Kira & Aidat",
  "Ulaşım & Akaryakıt",
  "Yeme & İçme",
  "Sağlık & Kişisel Bakım",
  "Giyim & Alışveriş",
  "Eğitim & Kitap",
  "Oyun",
  "Eğlence & Sosyal",
  "Vergi & Resmi Gider",
  "Diğer Gider"
];

const INCOME_CATEGORIES = [
  "Maaş",
  "Freelance & Ek Gelir",
  "Ticari & Satış Geliri",
  "Kira Geliri",
  "Yatırım",
  "Burs & Harçlık",
  "Diğer Gelir"
];

function jsonHeaders() {
  return { "Content-Type": "application/json" };
}

function setRecType(type) {
  recType = type;
  document.getElementById("btnRecExpense").className = "type-btn" + (type === "EXPENSE" ? " active-expense" : "");
  document.getElementById("btnRecIncome").className = "type-btn" + (type === "INCOME" ? " active-income" : "");
  populateCategorySelect("recCategory", type);
}

function getMonthParam() {
  const y = selectedDate.getFullYear();
  const m = String(selectedDate.getMonth() + 1).padStart(2, "0");
  return `${y}-${m}`;
}

function isCurrentOrFutureMonth(date) {
  const now = new Date();
  return date.getFullYear() > now.getFullYear() ||
    (date.getFullYear() === now.getFullYear() && date.getMonth() >= now.getMonth());
}

function isPastMonth(date) {
  const now = new Date();
  return date.getFullYear() < now.getFullYear() ||
    (date.getFullYear() === now.getFullYear() && date.getMonth() < now.getMonth());
}

function updateMonthUI() {
  const label = selectedDate.toLocaleDateString("tr-TR", { month: "long", year: "numeric" });
  const formatted = label.charAt(0).toUpperCase() + label.slice(1);
  document.getElementById("currentMonthLabel").textContent = formatted;

  const nextBtn = document.getElementById("nextMonthBtn");
  if (nextBtn) {
    const disabled = isCurrentOrFutureMonth(selectedDate);
    nextBtn.disabled = disabled;
    nextBtn.style.opacity = disabled ? "0.35" : "1";
    nextBtn.style.cursor = disabled ? "not-allowed" : "pointer";
  }

  const past = isPastMonth(selectedDate);
  ["topAddTxBtn", "tableAddTxBtn"].forEach(id => {
    const btn = document.getElementById(id);
    if (!btn) return;
    btn.disabled = past;
    btn.style.opacity = past ? "0.4" : "1";
    btn.style.cursor = past ? "not-allowed" : "pointer";
    btn.title = past ? "Geçmiş aylara yeni işlem eklenemez" : "";
  });
}

function changeMonth(delta) {
  if (delta > 0 && isCurrentOrFutureMonth(selectedDate)) return;
  selectedDate.setDate(1);
  selectedDate.setMonth(selectedDate.getMonth() + delta);
  updateMonthUI();
  if (!document.getElementById("monthPopover").classList.contains("hidden")) {
    pickerYear = selectedDate.getFullYear();
    renderMonthGrid();
  }
  Promise.all([loadSummary(), loadTransactions(), loadLimits(), loadRecurring()]);
}

function toggleMonthPopover() {
  const popover = document.getElementById("monthPopover");
  const willOpen = popover.classList.contains("hidden");
  if (willOpen) {
    pickerYear = selectedDate.getFullYear();
    renderMonthGrid();
    popover.classList.remove("hidden");
  } else {
    popover.classList.add("hidden");
  }
}

function closeMonthPopover() {
  const popover = document.getElementById("monthPopover");
  if (popover) popover.classList.add("hidden");
}

function changePickerYear(delta) {
  const currentYear = new Date().getFullYear();
  if (delta > 0 && pickerYear >= currentYear) return;
  pickerYear += delta;
  renderMonthGrid();
}

function renderMonthGrid() {
  const now = new Date();
  const nowYear = now.getFullYear();
  const nowMonth = now.getMonth();
  const selYear = selectedDate.getFullYear();
  const selMonth = selectedDate.getMonth();

  document.getElementById("pickerYearLabel").textContent = String(pickerYear);

  const nextYearBtn = document.getElementById("pickerNextYearBtn");
  if (nextYearBtn) {
    nextYearBtn.disabled = pickerYear >= nowYear;
  }

  const grid = document.getElementById("monthGrid");
  grid.innerHTML = TURKISH_MONTHS.map((name, idx) => {
    const isFuture = pickerYear > nowYear || (pickerYear === nowYear && idx > nowMonth);
    const isActive = pickerYear === selYear && idx === selMonth;
    const isCurrent = pickerYear === nowYear && idx === nowMonth;
    const classes = [
      "month-cell-btn",
      isActive ? "active" : "",
      isCurrent ? "current" : ""
    ].filter(Boolean).join(" ");

    return `<button type="button" class="${classes}" ${isFuture ? "disabled" : ""} data-year="${pickerYear}" data-month="${idx}">${name}</button>`;
  }).join("");
}

function selectMonthYear(year, monthIndex) {
  const now = new Date();
  if (year > now.getFullYear() || (year === now.getFullYear() && monthIndex > now.getMonth())) {
    return;
  }
  selectedDate = new Date(year, monthIndex, 1);
  updateMonthUI();
  closeMonthPopover();
  Promise.all([loadSummary(), loadTransactions(), loadLimits(), loadRecurring()]);
}

function jumpToCurrentMonth() {
  const now = new Date();
  selectMonthYear(now.getFullYear(), now.getMonth());
}

document.addEventListener("click", (e) => {
  const container = document.getElementById("monthPickerContainer");
  if (container && !container.contains(e.target)) {
    closeMonthPopover();
  }
});

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") closeMonthPopover();
});

document.getElementById("monthGrid")?.addEventListener("click", (e) => {
  const btn = e.target.closest("button[data-year][data-month]");
  if (!btn || btn.disabled) return;
  selectMonthYear(Number(btn.dataset.year), Number(btn.dataset.month));
});

function formatShortDate(isoStr) {
  if (!isoStr) return "-";
  const d = new Date(isoStr);
  if (isNaN(d.getTime())) return "-";
  return `${String(d.getDate()).padStart(2, "0")}.${String(d.getMonth() + 1).padStart(2, "0")}`;
}

function formatTRY(val) {
  return new Intl.NumberFormat("tr-TR", { style: "currency", currency: "TRY" }).format(Number(val || 0));
}

const fxRateCache = { TRY: 1 };

function formatCurrency(val, currency = "TRY") {
  const cur = String(currency || "TRY").toUpperCase();
  try {
    return new Intl.NumberFormat("tr-TR", { style: "currency", currency: cur }).format(Number(val || 0));
  } catch (_) {
    return `${Number(val || 0).toFixed(2)} ${cur}`;
  }
}

async function fetchRateToTRY(currency) {
  const cur = String(currency || "TRY").toUpperCase();
  if (cur === "TRY") return 1;
  if (fxRateCache[cur]) return fxRateCache[cur];

  const res = await fetch(`/api/rates?from=${encodeURIComponent(cur)}`, {
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return null; }
  if (!res.ok) throw new Error(await res.text());

  const data = await res.json();
  const rate = Number(data.rate);
  if (!rate || rate <= 0) throw new Error("Geçersiz kur");
  fxRateCache[cur] = rate;
  return rate;
}

async function updateTxFxPreview() {
  const previewEl = document.getElementById("txFxPreview");
  const currencyEl = document.getElementById("txCurrency");
  const amountEl = document.getElementById("txAmount");
  if (!previewEl || !currencyEl || !amountEl) return;

  const currency = currencyEl.value || "TRY";
  if (currency === "TRY") {
    previewEl.style.display = "none";
    previewEl.textContent = "";
    return;
  }

  previewEl.style.display = "block";
  previewEl.textContent = `Anlık ${currency}/TRY kuru yükleniyor...`;

  try {
    const rate = await fetchRateToTRY(currency);
    if (!rate || currencyEl.value !== currency) return;

    const amount = parseFloat(amountEl.value);
    const rateFormatted = rate.toLocaleString("tr-TR", {
      minimumFractionDigits: 2,
      maximumFractionDigits: 4
    });

    if (!isNaN(amount) && amount > 0) {
      previewEl.textContent = `≈ ${formatTRY(amount * rate)} (1 ${currency} = ${rateFormatted} ₺)`;
    } else {
      previewEl.textContent = `Güncel Kur: 1 ${currency} = ${rateFormatted} ₺`;
    }
  } catch (_) {
    if (currencyEl.value === currency) {
      previewEl.textContent = "Kur önizlemesi alınamadı; kayıt sırasında tekrar denenecektir.";
    }
  }
}


function formatDueDate(dueDay) {
  const year = selectedDate.getFullYear();
  const month = selectedDate.getMonth() + 1;
  const lastDayOfMonth = new Date(year, month, 0).getDate();
  const effectiveDay = Math.min(Number(dueDay) || 1, lastDayOfMonth);
  return `${String(effectiveDay).padStart(2, "0")}.${String(month).padStart(2, "0")}`;
}

function escapeHtml(str) {
  return String(str ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function getInitials(name) {
  const parts = String(name || "").trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "BB";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

function redirectToAuth() {
  localStorage.removeItem("session_id");
  localStorage.removeItem("user_id");
  localStorage.removeItem("account_type");
  window.location.href = "/auth";
}

function showBoxAlert(boxId, type, msg) {
  const box = document.getElementById(boxId);
  box.className = "tx-alert " + type;
  box.textContent = msg;
}

function clearBoxAlert(boxId) {
  const box = document.getElementById(boxId);
  box.className = "tx-alert";
  box.textContent = "";
}

function closeModal(modalId) {
  document.getElementById(modalId).classList.add("hidden");
}

function openTxModal() {
  if (isPastMonth(selectedDate)) return;
  clearBoxAlert("txAlert");
  populateCategorySelect("txCategory", txType);
  const currencyEl = document.getElementById("txCurrency");
  if (currencyEl) currencyEl.value = "TRY";
  updateTxFxPreview();
  document.getElementById("txModal").classList.remove("hidden");
}


function openLimitModal(category = "", amount = "") {
  clearBoxAlert("limitAlert");
  const catSelect = document.getElementById("limitCategory");
  const amtInput = document.getElementById("limitAmount");
  const titleEl = document.querySelector("#limitModal .modal-title");

  if (category) {
    titleEl.textContent = "Kategori Limitini Düzenle";
    populateCategorySelect("limitCategory", "EXPENSE", category);
    catSelect.disabled = true;
    amtInput.value = amount;
  } else {
    titleEl.textContent = "Kategori Limiti Belirle";
    populateCategorySelect("limitCategory", "EXPENSE");
    catSelect.disabled = false;
    amtInput.value = "";
  }

  document.getElementById("limitModal").classList.remove("hidden");
}

function openRecModal() {
  clearBoxAlert("recAlert");
  populateCategorySelect("recCategory", recType);
  document.getElementById("recModal").classList.remove("hidden");
}

function setTxType(type) {
  txType = type;
  document.getElementById("btnExpense").className = "type-btn" + (type === "EXPENSE" ? " active-expense" : "");
  document.getElementById("btnIncome").className = "type-btn" + (type === "INCOME" ? " active-income" : "");
  populateCategorySelect("txCategory", type);
}

async function handleCreateTransaction(e) {
  e.preventDefault();
  clearBoxAlert("txAlert");

  const btn = document.getElementById("txSubmitBtn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Kaydediliyor...";
  }

  const category = resolveCategoryValue("txCategory", "txCategoryCustom");
  if (!category || category === "__CUSTOM__") {
    showBoxAlert("txAlert", "error", "Lütfen geçerli bir kategori seçin veya yazın.");
    if (btn) {
      btn.disabled = false;
      btn.textContent = "İşlemi Kaydet";
    }
    return;
  }

  const payload = {
    title: document.getElementById("txTitle").value.trim(),
    amount: parseFloat(document.getElementById("txAmount").value),
    currency: document.getElementById("txCurrency")?.value || "TRY",
    type: txType,
    category: category
  };


  try {
    const res = await fetch("/api/transactions", {
      method: "POST",
      credentials: "same-origin",
      headers: jsonHeaders(),
      body: JSON.stringify(payload)
    });
    if (res.status === 401) { redirectToAuth(); return; }
    const text = await res.text();
    if (!res.ok) {
      showBoxAlert("txAlert", "error", `Hata (${res.status}): ${text}`);
      return;
    }

    document.getElementById("txTitle").value = "";
    document.getElementById("txAmount").value = "";
    const currencyEl = document.getElementById("txCurrency");
    if (currencyEl) currencyEl.value = "TRY";
    updateTxFxPreview();
    populateCategorySelect("txCategory", txType);
    closeModal("txModal");
    await Promise.all([loadSummary(), loadTransactions(), loadLimits(), loadBadges(true)]);
  } catch (err) {
    showBoxAlert("txAlert", "error", "Bağlantı hatası: " + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "İşlemi Kaydet";
    }
  }
}

async function loadProfile() {
  const res = await fetch("/api/profile", { credentials: "same-origin" });
  if (res.status === 401) { redirectToAuth(); return false; }
  if (!res.ok) return false;
  const data = await res.json();

  if (data.user_id || data.id) {
    currentUserId = String(data.user_id || data.id);
  }

  document.getElementById("userInitials").textContent = getInitials(data.full_name);
  document.getElementById("sidebarFullName").textContent = data.full_name || "Kullanıcı";
  document.getElementById("sidebarEmail").textContent = data.email || "";

  const isCorp = data.account_type === "CORPORATE";
  document.getElementById("sidebarAccountType").textContent = isCorp ? "Kurumsal Hesap" : "Bireysel Hesap";
  document.getElementById("accountBadge").textContent = isCorp ? "KURUMSAL" : "BİREYSEL";
  document.getElementById("welcomeHeading").textContent = `Hoş geldin, ${data.full_name || "Kullanıcı"}`;

  if (isCorp && data.company) {
    document.getElementById("companySub").textContent =
      `${data.company.company_name} • VKN: ${data.company.tax_number}${data.company.tax_office ? " (" + data.company.tax_office + " VD)" : ""}`;
  }
  return true;
}

function updateSummaryCards(income, expense) {
  const inc = Number(income || 0);
  const exp = Number(expense || 0);
  const net = inc - exp;

  document.getElementById("totalIncome").textContent = formatTRY(inc);
  document.getElementById("totalExpense").textContent = formatTRY(exp);
  document.getElementById("netBalance").textContent = formatTRY(net);

  const expenseRatio = inc > 0 ? Math.round((exp / inc) * 1000) / 10 : 0;
  const savingsRatio = inc > 0 ? Math.round((net / inc) * 1000) / 10 : 0;

  document.getElementById("expenseRatioBadge").textContent = `%${expenseRatio} bütçe oranı`;
  document.getElementById("savingsRatioBadge").textContent = `%${savingsRatio} Net Tasarruf`;
}

function clearSpotlight() {
  if (spotlightTimer) {
    clearTimeout(spotlightTimer);
    spotlightTimer = null;
  }
  document.querySelectorAll(".content .card").forEach(card => {
    card.classList.remove("spotlight-active", "spotlight-dimmed");
  });
}

function focusSection(e, targetId, navEl) {
  if (e) e.preventDefault();

  document.querySelectorAll(".nav-list .nav-item").forEach(item => {
    item.classList.remove("active");
  });
  if (navEl) navEl.classList.add("active");

  clearSpotlight();

  if (targetId === "top") {
    window.scrollTo({ top: 0, behavior: "smooth" });
    return;
  }

  const targetCard = document.getElementById(targetId);
  if (!targetCard) return;

  targetCard.scrollIntoView({ behavior: "smooth", block: "center" });

  document.querySelectorAll(".content .card").forEach(card => {
    if (card === targetCard) {
      card.classList.add("spotlight-active");
    } else {
      card.classList.add("spotlight-dimmed");
    }
  });

  spotlightTimer = setTimeout(() => {
    clearSpotlight();
  }, 2000);
}

async function loadSummary() {
  if (!currentUserId) return;
  const res = await fetch(
    `/api/summary/${encodeURIComponent(currentUserId)}?month=${encodeURIComponent(getMonthParam())}`,
    { credentials: "same-origin" }
  );
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  updateSummaryCards(data.total_income, data.total_expense);
}

function renderCategoryDonut(items) {
  const expenses = items.filter(i => i.type === "EXPENSE");
  const totalsByCat = {};
  let grandTotal = 0;

  for (const item of expenses) {
    const cat = item.category || "Genel";
    const amt = Number(item.amount || 0);
    totalsByCat[cat] = (totalsByCat[cat] || 0) + amt;
    grandTotal += amt;
  }

  const entries = Object.entries(totalsByCat).sort((a, b) => b[1] - a[1]);
  document.getElementById("categoryCountBadge").textContent = `${entries.length} Kategori`;
  document.getElementById("donutTotalLabel").textContent = formatTRY(grandTotal);

  const svg = document.getElementById("donutSvg");
  const legend = document.getElementById("categoryLegend");

  if (entries.length === 0 || grandTotal <= 0) {
    svg.innerHTML = `<circle cx="50" cy="50" fill="transparent" r="38" stroke="#f1f5f9" stroke-width="14"></circle>`;
    legend.innerHTML = `<div class="empty-cell">Henüz gider kaydı bulunmuyor.</div>`;
    return;
  }

  const colors = ["#2563eb", "#0d9488", "#8b5cf6", "#f59e0b", "#e11d48"];
  const circumference = 2 * Math.PI * 38;
  let offset = 0;
  let circlesHtml = `<circle cx="50" cy="50" fill="transparent" r="38" stroke="#f1f5f9" stroke-width="14"></circle>`;
  let legendHtml = "";

  entries.slice(0, 5).forEach(([cat, amount], idx) => {
    const pct = (amount / grandTotal) * 100;
    const dash = (pct / 100) * circumference;
    const color = colors[idx % colors.length];

    circlesHtml += `<circle cx="50" cy="50" fill="transparent" r="38" stroke="${color}" stroke-dasharray="${dash.toFixed(2)} ${circumference.toFixed(2)}" stroke-dashoffset="${(-offset).toFixed(2)}" stroke-width="14"></circle>`;
    offset += dash;

    legendHtml += `
      <div class="legend-item">
        <div class="legend-left">
          <span class="legend-dot" style="background:${color};"></span>
          <span title="${escapeHtml(cat)}">${escapeHtml(cat)}</span>
        </div>
        <div class="legend-right">
          <span class="legend-amount">${formatTRY(amount)}</span>
          <span class="legend-pct">%${pct.toFixed(1)}</span>
        </div>
      </div>
    `;
  });

  svg.innerHTML = circlesHtml;
  legend.innerHTML = legendHtml;
}

async function loadTransactions() {
  const res = await fetch(`/api/transactions?month=${encodeURIComponent(getMonthParam())}`, {
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const items = data.transactions || [];
  document.getElementById("txCount").textContent = `${items.length} kayıt`;

  renderCategoryDonut(items);
  const calcIncome = items.filter(i => i.type === "INCOME").reduce((s, i) => s + Number(i.amount || 0), 0);
  const calcExpense = items.filter(i => i.type === "EXPENSE").reduce((s, i) => s + Number(i.amount || 0), 0);
  updateSummaryCards(calcIncome, calcExpense);

  const tbody = document.getElementById("txTableBody");
  if (items.length === 0) {
    tbody.innerHTML = `<tr><td colspan="5" class="empty-cell">Bu ay için işlem kaydı bulunmuyor.</td></tr>`;
    return;
  }

    tbody.innerHTML = items.map(item => {
    const isInc = item.type === "INCOME";
    const sign = isInc ? "+" : "-";
    const txId = Number(item.id) || 0;
    const currency = String(item.currency || "TRY").toUpperCase();
    const isFx = currency !== "TRY" && Number(item.original_amount) > 0;
    const fxSub = isFx
      ? `<div style="font-size:11px;font-weight:500;color:#64748b;margin-top:2px;">${formatCurrency(item.original_amount, currency)} • Kur: ${Number(item.exchange_rate || 0).toLocaleString("tr-TR", { minimumFractionDigits: 2, maximumFractionDigits: 4 })}</div>`
      : "";

    return `
      <tr>
        <td style="color:#64748b;font-weight:600;white-space:nowrap;">${formatShortDate(item.created_at)}</td>
        <td>
          <div class="tx-title-cell">
            <div class="tx-sign-box ${isInc ? "tx-sign-inc" : "tx-sign-exp"}">${sign}</div>
            <span>${escapeHtml(item.title)}</span>
          </div>
        </td>
        <td><span class="cat-pill ${isInc ? "cat-pill-inc" : "cat-pill-exp"}" title="${escapeHtml(item.category)}">${escapeHtml(item.category)}</span></td>
        <td class="right ${isInc ? "amt-inc" : "amt-exp"}">
          <div>${sign} ${formatTRY(item.amount)}</div>
          ${fxSub}
        </td>
        <td class="right">
          <button type="button" class="mini-del-btn" data-action="delete-tx" data-id="${txId}" title="İşlemi Sil">×</button>
        </td>
      </tr>
    `;
  }).join("");

}

document.getElementById("txTableBody")?.addEventListener("click", (e) => {
  const btn = e.target.closest('button[data-action="delete-tx"]');
  if (!btn) return;
  deleteTransaction(Number(btn.dataset.id));
});

async function deleteTransaction(id) {
  if (!id) return;
  const res = await fetch(`/api/transactions/${encodeURIComponent(id)}`, {
    method: "DELETE",
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (res.ok) {
  await Promise.all([loadSummary(), loadTransactions(), loadLimits(), loadBadges(true)]);
  }
}

async function loadLimits() {
  const res = await fetch(`/api/limits?month=${encodeURIComponent(getMonthParam())}`, {
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const items = data.limits || [];
  const container = document.getElementById("limitsList");

  if (items.length === 0) {
    container.innerHTML = `<div class="empty-cell">Henüz kategori limiti tanımlanmadı. Sağ üstteki <strong>+ Limit Ekle</strong> butonundan ekleyebilirsiniz.</div>`;
    return;
  }

  container.innerHTML = items.map(item => {
    const pct = Number(item.percentage || 0);
    const width = Math.min(pct, 100);
    let badgeClass = "limit-badge-teal";
    let fillClass = "fill-teal";
    let numClass = "limit-numbers";
    let badgeText = `%${Math.round(pct)}`;

    if (item.status === "EXCEEDED") {
      badgeClass = "limit-badge-rose";
      fillClass = "fill-rose";
      numClass = "limit-numbers danger";
      badgeText = `%${Math.round(pct)} aşıldı`;
    } else if (item.status === "WARNING") {
      badgeClass = "limit-badge-amber";
      fillClass = "fill-amber-striped";
    }

    const limitId = Number(item.id) || 0;
    const monthlyLimit = Number(item.monthly_limit) || 0;

    return `
      <div>
        <div class="limit-head">
          <span class="limit-name-wrap">
            <span class="limit-cat-text" title="${escapeHtml(item.category)}">${escapeHtml(item.category)}</span>
            <span class="${badgeClass}">${badgeText}</span>
          </span>
          <span class="limit-right-wrap">
            <span class="${numClass}"><strong>${formatTRY(item.spent)}</strong> / ${formatTRY(monthlyLimit)}</span>
            <button type="button" class="mini-del-btn" data-action="edit-limit" data-category="${escapeHtml(item.category)}" data-limit="${monthlyLimit}" title="Limiti Düzenle">✎</button>
            <button type="button" class="mini-del-btn" data-action="delete-limit" data-id="${limitId}" title="Limiti Sil">×</button>
          </span>
        </div>
        <div class="progress-track">
          <div class="threshold-line" title="Bütçe Uyarı Eşiği (%80)"></div>
          <div class="progress-fill ${fillClass}" style="width: ${width}%;"></div>
        </div>
      </div>
    `;
  }).join("");
}

document.getElementById("limitsList")?.addEventListener("click", (e) => {
  const editBtn = e.target.closest('button[data-action="edit-limit"]');
  if (editBtn) {
    openLimitModal(editBtn.dataset.category || "", editBtn.dataset.limit || "");
    return;
  }
  const delBtn = e.target.closest('button[data-action="delete-limit"]');
  if (delBtn) {
    deleteLimit(Number(delBtn.dataset.id));
  }
});

async function deleteLimit(id) {
  if (!id) return;
  if (!confirm("Bu kategori limitini silmek istediğinize emin misiniz?")) return;
  const res = await fetch(`/api/limits/${encodeURIComponent(id)}`, {
    method: "DELETE",
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (res.ok) {
    await Promise.all([loadLimits(), loadBadges(true)]);
  } else {
    alert("Limit silinemedi: " + (await res.text()));
  }
}

async function loadRecurring() {
  const res = await fetch("/api/recurring", { credentials: "same-origin" });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const items = data.recurring || [];
  document.getElementById("recCount").textContent = `${items.length} kayıt`;

  let fixedIncome = 0;
  let fixedExpense = 0;

  const listEl = document.getElementById("recurringList");
  if (items.length === 0) {
    listEl.innerHTML = `<li class="empty-cell">Henüz düzenli gelir veya gider kaydı yok.</li>`;
  } else {
    listEl.innerHTML = items.map(item => {
      const isInc = item.type === "INCOME";
      const amt = Number(item.amount || 0);
      if (isInc) fixedIncome += amt;
      else fixedExpense += amt;

      const sign = isInc ? "+" : "-";
      const boxStyle = isInc
        ? "background:var(--emerald-50);border-color:#a7f3d0;"
        : "background:var(--rose-50);border-color:#fecdd3;";
      const dateStyle = isInc
        ? "background:#d1fae5;color:var(--emerald-700);"
        : "background:#ffe4e6;color:var(--rose-700);";
      const amtStyle = isInc
        ? "color:var(--emerald-700);"
        : "color:var(--rose-700);";
      const recId = Number(item.id) || 0;

      return `
        <li class="bill-item" style="${boxStyle}">
          <div class="bill-left">
            <span class="bill-date" style="${dateStyle}">${formatDueDate(item.due_day)}</span>
            <div style="min-width:0;">
              <div class="bill-name">${escapeHtml(item.title)}</div>
              <div class="bill-vendor">${escapeHtml(item.vendor || item.category)}</div>
            </div>
          </div>
          <div class="bill-right">
            <span class="bill-amt" style="${amtStyle}">${sign} ${formatTRY(amt)}</span>
            <button type="button" class="mini-del-btn" data-action="delete-rec" data-id="${recId}" title="Sil">×</button>
          </div>
        </li>
      `;
    }).join("");
  }

  const net = fixedIncome - fixedExpense;
  const netEl = document.getElementById("recurringNetValue");
  if (netEl) {
    netEl.textContent = (net > 0 ? "+ " : "") + formatTRY(net);
    netEl.style.color = net > 0 ? "var(--emerald-600)" : (net < 0 ? "var(--rose-600)" : "var(--text)");
  }

  if (Number(data.auto_applied || 0) > 0) {
    await Promise.all([loadSummary(), loadTransactions(), loadLimits()]);
  }
}

document.getElementById("recurringList")?.addEventListener("click", (e) => {
  const btn = e.target.closest('button[data-action="delete-rec"]');
  if (!btn) return;
  deleteRecurring(Number(btn.dataset.id));
});

async function handleCreateRecurring(e) {
  e.preventDefault();
  clearBoxAlert("recAlert");

  const btn = document.getElementById("recSubmitBtn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Kaydediliyor...";
  }

  const category = resolveCategoryValue("recCategory", "recCategoryCustom");
  if (!category || category === "__CUSTOM__") {
    showBoxAlert("recAlert", "error", "Lütfen geçerli bir kategori seçin veya yazın.");
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Kaydet";
    }
    return;
  }

  const payload = {
    title: document.getElementById("recTitle").value.trim(),
    vendor: document.getElementById("recVendor").value.trim(),
    amount: parseFloat(document.getElementById("recAmount").value),
    type: recType,
    due_day: parseInt(document.getElementById("recDueDay").value, 10),
    category: category
  };

  try {
    const res = await fetch("/api/recurring", {
      method: "POST",
      credentials: "same-origin",
      headers: jsonHeaders(),
      body: JSON.stringify(payload)
    });
    if (res.status === 401) { redirectToAuth(); return; }
    const text = await res.text();
    if (!res.ok) {
      showBoxAlert("recAlert", "error", `Hata (${res.status}): ${text}`);
      return;
    }

    document.getElementById("recTitle").value = "";
    document.getElementById("recVendor").value = "";
    document.getElementById("recAmount").value = "";
    document.getElementById("recDueDay").value = "";
    populateCategorySelect("recCategory", recType);
    closeModal("recModal");
    await loadRecurring();
  } catch (err) {
    showBoxAlert("recAlert", "error", "Bağlantı hatası: " + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Kaydet";
    }
  }
}

async function handleSaveLimit(e) {
  e.preventDefault();
  clearBoxAlert("limitAlert");

  const btn = document.getElementById("limitSubmitBtn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Kaydediliyor...";
  }

  const category = resolveCategoryValue("limitCategory", "limitCategoryCustom");
  if (!category || category === "__CUSTOM__") {
    showBoxAlert("limitAlert", "error", "Lütfen geçerli bir kategori seçin veya yazın.");
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Limiti Kaydet";
    }
    return;
  }

  const payload = {
    category: category,
    monthly_limit: parseFloat(document.getElementById("limitAmount").value)
  };

  try {
    const res = await fetch("/api/limits", {
      method: "POST",
      credentials: "same-origin",
      headers: jsonHeaders(),
      body: JSON.stringify(payload)
    });
    if (res.status === 401) { redirectToAuth(); return; }
    const text = await res.text();
    if (!res.ok) {
      showBoxAlert("limitAlert", "error", `Hata (${res.status}): ${text}`);
      return;
    }

    const catSelect = document.getElementById("limitCategory");
    if (catSelect) catSelect.disabled = false;
    populateCategorySelect("limitCategory", "EXPENSE");
    document.getElementById("limitAmount").value = "";
    closeModal("limitModal");
    await Promise.all([loadLimits(), loadBadges(true)]);
  } catch (err) {
    showBoxAlert("limitAlert", "error", "Bağlantı hatası: " + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Limiti Kaydet";
    }
  }
}

async function deleteRecurring(id) {
  if (!id) return;
  const res = await fetch(`/api/recurring/${encodeURIComponent(id)}`, {
    method: "DELETE",
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (res.ok) await loadRecurring();
}

async function loadExportQuota() {
  const res = await fetch("/api/transactions/export-quota", { credentials: "same-origin" });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const badge = document.getElementById("exportQuotaBadge");
  const btn = document.getElementById("exportExcelBtn");
  const remaining = Number(data.remaining ?? 0);
  const limit = Number(data.limit ?? 3);

  if (badge) {
    badge.textContent = `${remaining}/${limit}`;
    badge.classList.toggle("empty", remaining <= 0);
  }
  if (btn) {
    btn.title = remaining > 0
      ? `Bu ay ${remaining} Excel indirme hakkınız kaldı.`
      : "Bu ayki Excel indirme limitinize ulaştınız.";
  }
}

async function downloadExcel() {
  const btn = document.getElementById("exportExcelBtn");
  btn.disabled = true;

  try {
    const month = getMonthParam();
    const res = await fetch(`/api/transactions/export?month=${encodeURIComponent(month)}`, {
      credentials: "same-origin"
    });

    if (res.status === 401) { redirectToAuth(); return; }
    if (!res.ok) {
      alert(await res.text());
      return;
    }

    const blob = await res.blob();
    const url = window.URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `BiButce_${month}.xlsx`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.URL.revokeObjectURL(url);

    await loadExportQuota();
  } catch (err) {
    alert("Excel indirilirken bağlantı hatası oluştu: " + err.message);
  } finally {
    btn.disabled = false;
  }
}

function populateCategorySelect(selectId, type = "EXPENSE", selectedValue = "") {
  const select = document.getElementById(selectId);
  if (!select) return;

  const list = type === "INCOME" ? [...INCOME_CATEGORIES] : [...EXPENSE_CATEGORIES];
  if (selectedValue && !list.includes(selectedValue)) {
    list.unshift(selectedValue);
  }

  select.innerHTML =
    `<option value="" disabled ${selectedValue ? "" : "selected"}>Kategori seçin...</option>` +
    list.map(cat => `<option value="${escapeHtml(cat)}" ${cat === selectedValue ? "selected" : ""}>${escapeHtml(cat)}</option>`).join("") +
    `<option value="__CUSTOM__">+ Diğer (Özel Kategori Yaz)</option>`;

  const customInput = document.getElementById(selectId + "Custom");
  if (customInput) {
    customInput.style.display = "none";
    customInput.required = false;
    customInput.value = "";
  }
}

function toggleCustomCategory(selectId, customInputId) {
  const select = document.getElementById(selectId);
  const customInput = document.getElementById(customInputId);
  if (!select || !customInput) return;

  const isCustom = select.value === "__CUSTOM__";
  customInput.style.display = isCustom ? "block" : "none";
  customInput.required = isCustom;
  if (isCustom) customInput.focus();
}

function resolveCategoryValue(selectId, customInputId) {
  const select = document.getElementById(selectId);
  const customInput = document.getElementById(customInputId);
  if (!select) return "";
  if (select.value === "__CUSTOM__") {
    return (customInput?.value || "").trim();
  }
  return select.value.trim();
}

function toggleMobileSidebar() {
  const sidebar = document.querySelector(".sidebar");
  const backdrop = document.getElementById("sidebarBackdrop");
  if (!sidebar) return;

  const isOpen = sidebar.classList.toggle("mobile-open");
  backdrop?.classList.toggle("open", isOpen);
  document.body.style.overflow = isOpen ? "hidden" : "";
}

function closeMobileSidebar() {
  document.querySelector(".sidebar")?.classList.remove("mobile-open");
  document.getElementById("sidebarBackdrop")?.classList.remove("open");
  document.body.style.overflow = "";
}

document.querySelector(".sidebar")?.addEventListener(
  "click",
  (e) => {
    if (e.target.closest(".nav-item")) {
      closeMobileSidebar();
    }
  },
  true
);

async function handleLogout() {
  try {
    await fetch("/api/logout", {
      method: "POST",
      credentials: "same-origin"
    });
  } finally {
    redirectToAuth();
  }
}

populateCategorySelect("txCategory", "EXPENSE");
populateCategorySelect("limitCategory", "EXPENSE");
populateCategorySelect("recCategory", "EXPENSE");


const BADGE_META = {
  DISCIPLINED_BUDGETER: { icon: "🛡️", title: "Disiplinli Bütçeci" },
  GOAL_HUNTER: { icon: "🎯", title: "Hedef Avcısı" },
  CONSISTENT_LOGGER: { icon: "🔥", title: "Düzenli Kayıtçı" }
};

let badgeToastTimer = null;

function showBadgeToast(codes) {
  if (!Array.isArray(codes) || codes.length === 0) return;
  const toast = document.getElementById("badgeToast");
  if (!toast) return;

  const first = BADGE_META[codes[0]] || { icon: "🏆", title: codes[0] };
  const names = codes.map(c => (BADGE_META[c] ? BADGE_META[c].title : c)).join(", ");

  toast.innerHTML = `
    <span class="badge-toast-icon">${first.icon}</span>
    <div>
      <div class="badge-toast-title">Yeni Rozet Kazanıldı!</div>
      <div class="badge-toast-text">${escapeHtml(names)}</div>
    </div>
  `;
  toast.classList.remove("hidden");

  if (badgeToastTimer) clearTimeout(badgeToastTimer);
  badgeToastTimer = setTimeout(() => {
    toast.classList.add("hidden");
  }, 5000);
}

function openGoalModal() {
  clearBoxAlert("goalAlert");
  document.getElementById("goalTitle").value = "";
  document.getElementById("goalTarget").value = "";
  document.getElementById("goalCurrent").value = "0";
  document.getElementById("goalModal").classList.remove("hidden");
}

function openContributeModal(goalId, goalTitle) {
  clearBoxAlert("contributeAlert");
  document.getElementById("contributeGoalId").value = String(goalId);
  document.getElementById("contributeGoalName").textContent = goalTitle || "Tasarruf Hedefi";
  document.getElementById("contributeAmount").value = "";
  document.getElementById("contributeModal").classList.remove("hidden");
  document.getElementById("contributeAmount").focus();
}

async function loadGoals() {
  const res = await fetch("/api/goals", { credentials: "same-origin" });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const items = data.goals || [];
  const countEl = document.getElementById("goalsCount");
  if (countEl) countEl.textContent = `${items.length} hedef`;

  const container = document.getElementById("goalsList");
  if (!container) return;

  if (items.length === 0) {
    container.innerHTML = `<div class="empty-cell">Henüz tasarruf hedefi eklenmedi. <strong>+ Hedef Ekle</strong> ile ilk hedefinizi oluşturabilirsiniz.</div>`;
    return;
  }

  container.innerHTML = items.map(goal => {
    const pct = Math.min(100, Math.max(0, Number(goal.percentage || 0)));
    const isDone = Boolean(goal.completed);
    const goalId = Number(goal.id) || 0;
    const remaining = Math.max(0, Number(goal.target_amount || 0) - Number(goal.current_amount || 0));

    return `
      <div class="goal-item ${isDone ? "completed" : ""}">
        <div class="goal-head">
          <div class="goal-title-wrap">
            <span class="goal-title" title="${escapeHtml(goal.title)}">${escapeHtml(goal.title)}</span>
            ${isDone ? `<span class="goal-done-pill">Tamamlandı</span>` : ""}
          </div>
          <div class="goal-actions">
            ${isDone ? "" : `<button type="button" class="goal-add-btn" data-action="contribute-goal" data-id="${goalId}" data-title="${escapeHtml(goal.title)}">+ Ekle</button>`}
            <button type="button" class="mini-del-btn" data-action="delete-goal" data-id="${goalId}" title="Hedefi Sil">×</button>
          </div>
        </div>
        <div class="goal-progress-track">
          <div class="goal-progress-fill" style="width: ${pct}%;"></div>
        </div>
        <div class="goal-foot">
          <span><strong>${formatTRY(goal.current_amount)}</strong> / ${formatTRY(goal.target_amount)}</span>
          <span>${isDone ? "%100" : `%${pct.toFixed(1)} • Kalan: ${formatTRY(remaining)}`}</span>
        </div>
      </div>
    `;
  }).join("");
}

document.getElementById("goalsList")?.addEventListener("click", (e) => {
  const addBtn = e.target.closest('button[data-action="contribute-goal"]');
  if (addBtn) {
    openContributeModal(Number(addBtn.dataset.id), addBtn.dataset.title || "");
    return;
  }
  const delBtn = e.target.closest('button[data-action="delete-goal"]');
  if (delBtn) {
    deleteGoal(Number(delBtn.dataset.id));
  }
});

async function handleCreateGoal(e) {
  e.preventDefault();
  clearBoxAlert("goalAlert");

  const btn = document.getElementById("goalSubmitBtn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Kaydediliyor...";
  }

  const payload = {
    title: document.getElementById("goalTitle").value.trim(),
    target_amount: parseFloat(document.getElementById("goalTarget").value),
    current_amount: parseFloat(document.getElementById("goalCurrent").value || "0")
  };

  try {
    const res = await fetch("/api/goals", {
      method: "POST",
      credentials: "same-origin",
      headers: jsonHeaders(),
      body: JSON.stringify(payload)
    });
    if (res.status === 401) { redirectToAuth(); return; }
    const text = await res.text();
    if (!res.ok) {
      showBoxAlert("goalAlert", "error", `Hata (${res.status}): ${text}`);
      return;
    }

    const data = JSON.parse(text);
    closeModal("goalModal");
    await Promise.all([loadGoals(), loadBadges(false)]);
    if (data.newly_unlocked?.length) {
      showBadgeToast(data.newly_unlocked);
    }
  } catch (err) {
    showBoxAlert("goalAlert", "error", "Bağlantı hatası: " + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Hedefi Kaydet";
    }
  }
}

async function handleContributeGoal(e) {
  e.preventDefault();
  clearBoxAlert("contributeAlert");

  const goalId = document.getElementById("contributeGoalId").value;
  const amount = parseFloat(document.getElementById("contributeAmount").value);
  const btn = document.getElementById("contributeSubmitBtn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Ekleniyor...";
  }

  try {
    const res = await fetch(`/api/goals/${encodeURIComponent(goalId)}/contribute`, {
      method: "POST",
      credentials: "same-origin",
      headers: jsonHeaders(),
      body: JSON.stringify({ amount })
    });
    if (res.status === 401) { redirectToAuth(); return; }
    const text = await res.text();
    if (!res.ok) {
      showBoxAlert("contributeAlert", "error", `Hata (${res.status}): ${text}`);
      return;
    }

    const data = JSON.parse(text);
    closeModal("contributeModal");
    await Promise.all([loadGoals(), loadBadges(false)]);
    if (data.newly_unlocked?.length) {
      showBadgeToast(data.newly_unlocked);
    }
  } catch (err) {
    showBoxAlert("contributeAlert", "error", "Bağlantı hatası: " + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Birikimi Ekle";
    }
  }
}

async function deleteGoal(id) {
  if (!id) return;
  if (!confirm("Bu tasarruf hedefini silmek istediğinize emin misiniz?")) return;

  const res = await fetch(`/api/goals/${encodeURIComponent(id)}`, {
    method: "DELETE",
    credentials: "same-origin"
  });
  if (res.status === 401) { redirectToAuth(); return; }
  if (res.ok) {
    await Promise.all([loadGoals(), loadBadges(false)]);
  }
}

async function loadBadges(showToast = false) {
  const res = await fetch("/api/badges", { credentials: "same-origin" });
  if (res.status === 401) { redirectToAuth(); return; }
  if (!res.ok) return;

  const data = await res.json();
  const items = data.badges || [];
  const countBadge = document.getElementById("badgesCountBadge");
  if (countBadge) {
    countBadge.textContent = `${Number(data.earned_count || 0)} / ${Number(data.total_count || items.length)} Kazanıldı`;
  }

  const container = document.getElementById("badgesList");
  if (!container) return;

  container.innerHTML = items.map(badge => {
    const meta = BADGE_META[badge.code] || { icon: "🏆", title: badge.title };
    const isEarned = Boolean(badge.earned);
    const target = Number(badge.progress_target || 0);
    const current = Number(badge.progress_current || 0);
    const pct = isEarned ? 100 : (target > 0 ? Math.min(100, Math.round((current / target) * 100)) : 0);
    const earnedSub = isEarned && badge.earned_at ? ` • ${formatShortDate(badge.earned_at)}` : "";

    return `
      <div class="badge-card ${isEarned ? "earned" : "locked"}">
        <div>
          <div class="badge-top">
            <div class="badge-icon">${meta.icon}</div>
            <span class="badge-status-pill ${isEarned ? "earned" : "locked"}">${isEarned ? "Kazanıldı" : "Kilitli"}</span>
          </div>
          <div class="badge-title">${escapeHtml(badge.title)}</div>
          <div class="badge-desc">${escapeHtml(badge.description)}</div>
        </div>
        <div>
          <div class="badge-progress-track">
            <div class="badge-progress-fill" style="width: ${pct}%;"></div>
          </div>
          <div class="badge-progress-text">${escapeHtml(badge.progress_text)}${earnedSub}</div>
        </div>
      </div>
    `;
  }).join("");

  if (showToast && Array.isArray(data.newly_unlocked) && data.newly_unlocked.length > 0) {
    showBadgeToast(data.newly_unlocked);
  }
}



async function refreshAll() {
  const ok = await loadProfile();
  if (!ok) return;

  await Promise.all([
    loadSummary(),
    loadTransactions(),
    loadLimits(),
    loadRecurring(),
    loadGoals(),
    loadBadges(false),
    loadExportQuota()
  ]);
}


updateMonthUI();
refreshAll();
