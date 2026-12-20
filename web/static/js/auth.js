let accountType = "INDIVIDUAL";
let pendingVerifyEmail = "";
let resendTimer = null;
let pendingResetEmail = "";
let resetResendTimer = null;

function showAlert(type, msg) {
  const box = document.getElementById("alertBox");
  box.className = "alert " + type;
  box.textContent = msg;
}

function hideAlert() {
  const box = document.getElementById("alertBox");
  box.className = "alert";
  box.textContent = "";
}

function stopResetCooldown() {
  if (resetResendTimer) {
    clearInterval(resetResendTimer);
    resetResendTimer = null;
  }
}

function setMode(mode) {
  hideAlert();
  stopResetCooldown();
  pendingResetEmail = "";
  const isLogin = mode === "login";
  document.getElementById("tabLogin").classList.toggle("active", isLogin);
  document.getElementById("tabRegister").classList.toggle("active", !isLogin);
  document.getElementById("loginForm").classList.toggle("hidden", !isLogin);
  document.getElementById("registerForm").classList.toggle("hidden", isLogin);
  document.getElementById("verifyForm").classList.add("hidden");
  document.getElementById("forgotForm")?.classList.add("hidden");
  document.getElementById("resetForm")?.classList.add("hidden");
  document.getElementById("mainTitle").textContent = isLogin ? "BiBütçe'ye Giriş Yap" : "BiBütçe'ye Kayıt Ol";
  document.getElementById("badgeText").textContent = isLogin ? "Finansal Özgürlüğüne Hoş Geldin" : "Bireysel veya Kurumsal Kayıt";
}

function startResendCooldown(seconds = 120) {
  const btn = document.getElementById("resendBtn");
  if (!btn) return;
  if (resendTimer) clearInterval(resendTimer);

  let remaining = Number(seconds) || 120;
  btn.disabled = true;
  btn.textContent = `Kodu Tekrar Gönder (${remaining} sn)`;

  resendTimer = setInterval(() => {
    remaining -= 1;
    if (remaining <= 0) {
      clearInterval(resendTimer);
      resendTimer = null;
      btn.disabled = false;
      btn.textContent = "Kodu Tekrar Gönder";
    } else {
      btn.textContent = `Kodu Tekrar Gönder (${remaining} sn)`;
    }
  }, 1000);
}

function startResetCooldown(seconds = 120) {
  const btn = document.getElementById("resetResendBtn");
  if (!btn) return;
  stopResetCooldown();

  let remaining = Number(seconds) || 120;
  btn.disabled = true;
  btn.textContent = `Tekrar Gönder (${remaining} sn)`;

  resetResendTimer = setInterval(() => {
    remaining -= 1;
    if (remaining <= 0) {
      stopResetCooldown();
      btn.disabled = false;
      btn.textContent = "Kodu Tekrar Gönder";
    } else {
      btn.textContent = `Tekrar Gönder (${remaining} sn)`;
    }
  }, 1000);
}

function openForgotStep() {
  hideAlert();
  stopResetCooldown();
  document.getElementById("tabLogin").classList.remove("active");
  document.getElementById("tabRegister").classList.remove("active");
  document.getElementById("loginForm").classList.add("hidden");
  document.getElementById("registerForm").classList.add("hidden");
  document.getElementById("verifyForm").classList.add("hidden");
  document.getElementById("resetForm").classList.add("hidden");
  document.getElementById("forgotForm").classList.remove("hidden");

  document.getElementById("badgeText").textContent = "Şifre Yenileme";
  document.getElementById("mainTitle").textContent = "Şifremi Unuttum";
  document.getElementById("forgotEmail").focus();
}

function openResetStep(email, alertType, alertMsg, cooldownSeconds = 120) {
  pendingResetEmail = email;
  document.getElementById("forgotForm").classList.add("hidden");
  document.getElementById("resetForm").classList.remove("hidden");
  document.getElementById("resetTargetEmail").textContent = email;
  document.getElementById("resetCode").value = "";
  document.getElementById("resetNewPassword").value = "";
  document.getElementById("resetNewPasswordConfirm").value = "";

  if (alertMsg) showAlert(alertType, alertMsg);
  startResetCooldown(cooldownSeconds);
  document.getElementById("resetCode").focus();
}

function backToLogin(alertType = "", alertMsg = "") {
  setMode("login");
  if (alertMsg) showAlert(alertType, alertMsg);
}

async function handleForgotPassword(e) {
  e.preventDefault();
  hideAlert();
  const email = document.getElementById("forgotEmail").value.trim();
  const btn = document.getElementById("forgotSubmitBtn");
  btn.disabled = true;
  btn.textContent = "Gönderiliyor...";

  try {
    const res = await fetch("/api/forgot-password", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email })
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", text);
      const retryAfter = parseInt(res.headers.get("Retry-After") || "0", 10);
      if (res.status === 429 && retryAfter > 0) {
        openResetStep(email, "error", text, retryAfter);
      }
      return;
    }

    const data = JSON.parse(text);
    openResetStep(email, "success", data.message, 120);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "Sıfırlama Kodu Gönder";
  }
}

async function handleResendResetCode() {
  if (!pendingResetEmail) return;
  hideAlert();
  const btn = document.getElementById("resetResendBtn");
  btn.disabled = true;
  btn.textContent = "Gönderiliyor...";

  try {
    const res = await fetch("/api/forgot-password", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email: pendingResetEmail })
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", text);
      const retryAfter = parseInt(res.headers.get("Retry-After") || "0", 10);
      if (res.status === 429 && retryAfter > 0) {
        startResetCooldown(retryAfter);
      } else {
        btn.disabled = false;
        btn.textContent = "Kodu Tekrar Gönder";
      }
      return;
    }

    const data = JSON.parse(text);
    showAlert("success", data.message);
    startResetCooldown(120);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
    btn.disabled = false;
    btn.textContent = "Kodu Tekrar Gönder";
  }
}

async function handleResetPassword(e) {
  e.preventDefault();
  hideAlert();

  const code = document.getElementById("resetCode").value.trim();
  const newPassword = document.getElementById("resetNewPassword").value;
  const confirmPassword = document.getElementById("resetNewPasswordConfirm").value;

  if (!/^\d{6}$/.test(code)) {
    showAlert("error", "Lütfen 6 haneli doğrulama kodunu eksiksiz girin.");
    return;
  }
  if (newPassword !== confirmPassword) {
    showAlert("error", "Yeni şifreler birbiriyle eşleşmiyor.");
    return;
  }

  const btn = document.getElementById("resetSubmitBtn");
  btn.disabled = true;
  btn.textContent = "Güncelleniyor...";

  try {
    const res = await fetch("/api/reset-password", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        email: pendingResetEmail,
        code,
        new_password: newPassword
      })
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", text);
      return;
    }

    const data = JSON.parse(text);
    backToLogin("success", data.message);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "Şifreyi Güncelle";
  }
}

function openVerifyStep(email, alertType, alertMsg) {
  pendingVerifyEmail = email;
  document.getElementById("tabLogin").classList.remove("active");
  document.getElementById("tabRegister").classList.remove("active");
  document.getElementById("loginForm").classList.add("hidden");
  document.getElementById("registerForm").classList.add("hidden");
  document.getElementById("verifyForm").classList.remove("hidden");

  document.getElementById("badgeText").textContent = "E-posta Doğrulaması";
  document.getElementById("mainTitle").textContent = "Hesabını Doğrula";
  document.getElementById("verifyTargetEmail").textContent = email;
  document.getElementById("verifyCode").value = "";

  if (alertMsg) {
    showAlert(alertType, alertMsg);
  }
  startResendCooldown(120);
  document.getElementById("verifyCode").focus();
}

async function handleResendCode() {
  if (!pendingVerifyEmail) return;
  hideAlert();
  const btn = document.getElementById("resendBtn");
  btn.disabled = true;
  btn.textContent = "Gönderiliyor...";

  try {
    const res = await fetch("/api/resend-verification", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email: pendingVerifyEmail })
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", `Kod gönderilemedi (${res.status}): ${text}`);
      const retryAfter = parseInt(res.headers.get("Retry-After") || "0", 10);
      if (res.status === 429 && retryAfter > 0) {
        startResendCooldown(retryAfter);
      } else {
        btn.disabled = false;
        btn.textContent = "Kodu Tekrar Gönder";
      }
      return;
    }

    const data = JSON.parse(text);
    showAlert("success", data.message || "Yeni doğrulama kodu e-posta adresinize gönderildi.");
    startResendCooldown(120);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
    btn.disabled = false;
    btn.textContent = "Kodu Tekrar Gönder";
  }
}

function selectAccountType(type) {
  accountType = type;
  const isCorp = type === "CORPORATE";
  document.getElementById("cardIndividual").classList.toggle("active", !isCorp);
  document.getElementById("cardCorporate").classList.toggle("active", isCorp);
  document.getElementById("corporateBox").classList.toggle("active", isCorp);
  document.getElementById("fullNameLabel").textContent = isCorp ? "Yetkili Adı Soyadı" : "Ad Soyad";
  document.getElementById("regCompanyName").required = isCorp;
  document.getElementById("regTaxNumber").required = isCorp;
}

async function handleLogin(e) {
  e.preventDefault();
  hideAlert();
  const btn = document.getElementById("loginBtn");
  const email = document.getElementById("loginEmail").value.trim();
  btn.disabled = true;
  btn.textContent = "Giriş yapılıyor...";

  try {
    const res = await fetch("/api/login", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        email: email,
        password: document.getElementById("loginPassword").value
      })
    });
    const text = await res.text();
    if (!res.ok) {
      if (res.status === 403) {
        try {
          const errData = JSON.parse(text);
          if (errData.requires_verification) {
            openVerifyStep(errData.email || email, "error", errData.message);
            return;
          }
        } catch (_) {}
      }
      showAlert("error", `Hata (${res.status}): ${text}`);
      return;
    }

    // Eski sürümlerden tarayıcıda kalan anahtarları temizle (oturum artık yalnızca HttpOnly çerezde)
    localStorage.removeItem("session_id");
    localStorage.removeItem("user_id");
    localStorage.removeItem("account_type");

    showAlert("success", "Giriş başarılı, kontrol paneline yönlendiriliyorsunuz...");
    setTimeout(() => {
      window.location.href = "/dashboard";
    }, 500);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "Giriş Yap →";
  }
}

async function handleRegister(e) {
  e.preventDefault();
  hideAlert();
  const btn = document.getElementById("registerBtn");
  btn.disabled = true;
  btn.textContent = "Kaydediliyor...";

  const isCorp = accountType === "CORPORATE";
  const url = isCorp ? "/api/register/corporate" : "/api/register/individual";
  const payload = {
    full_name: document.getElementById("regFullName").value.trim(),
    email: document.getElementById("regEmail").value.trim(),
    password: document.getElementById("regPassword").value
  };

  if (isCorp) {
    payload.company_name = document.getElementById("regCompanyName").value.trim();
    payload.tax_number = document.getElementById("regTaxNumber").value.trim();
    payload.tax_office = document.getElementById("regTaxOffice").value.trim();
  }

  try {
    const res = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", `Kayıt hatası (${res.status}): ${text}`);
      return;
    }
    const data = JSON.parse(text);
    e.target.reset();
    selectAccountType("INDIVIDUAL");

    if (data.requires_verification) {
      openVerifyStep(data.email || payload.email, "success", data.message);
      return;
    }

    setMode("login");
    showAlert("success", `${data.message} Şimdi giriş yapabilirsiniz.`);
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "Hesap Oluştur";
  }
}

async function handleVerify(e) {
  e.preventDefault();
  hideAlert();
  const btn = document.getElementById("verifyBtn");
  const code = document.getElementById("verifyCode").value.trim();

  if (!pendingVerifyEmail) {
    showAlert("error", "Doğrulanacak e-posta adresi bulunamadı. Lütfen tekrar giriş yapmayı deneyin.");
    return;
  }

  btn.disabled = true;
  btn.textContent = "Doğrulanıyor...";

  try {
    const res = await fetch("/api/verify-email", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        email: pendingVerifyEmail,
        code: code
      })
    });
    const text = await res.text();
    if (!res.ok) {
      showAlert("error", `Doğrulama hatası (${res.status}): ${text}`);
      return;
    }

    const data = JSON.parse(text);
    const verifiedEmail = pendingVerifyEmail;
    pendingVerifyEmail = "";
    setMode("login");
    document.getElementById("loginEmail").value = verifiedEmail;
    showAlert("success", data.message || "E-posta adresiniz doğrulandı. Şimdi giriş yapabilirsiniz.");
  } catch (err) {
    showAlert("error", "Bağlantı hatası: " + err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "Hesabı Doğrula →";
  }
}
