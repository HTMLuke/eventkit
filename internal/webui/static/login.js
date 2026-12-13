const form = document.querySelector("#login-form");
const errorMessage = document.querySelector("#login-error");
const submitButton = form.querySelector("button[type=submit]");
const { api } = window.Eventkit;

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  errorMessage.hidden = true;
  submitButton.disabled = true;

  try {
    const formData = new FormData(form);
    await api("/api/auth/login", {
      method: "POST",
      body: JSON.stringify({
        username: formData.get("username"),
        password: formData.get("password")
      })
    });
    window.location.replace("/account-security.html");
  } catch (error) {
    errorMessage.textContent = error.message;
    errorMessage.hidden = false;
  } finally {
    submitButton.disabled = false;
  }
});

if (new URLSearchParams(window.location.search).has("expired")) {
  errorMessage.textContent = "Your session expired. Sign in again.";
  errorMessage.hidden = false;
}
