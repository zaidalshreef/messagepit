package websession

const appearanceControl = `<label class="auth-appearance"><span data-auth-text="Appearance">Appearance</span><select data-devlab-theme-select data-auth-label="Appearance" aria-label="Appearance"><option value="auto" data-auth-text="System">System</option><option value="light" data-auth-text="Light">Light</option><option value="dark" data-auth-text="Dark">Dark</option></select></label>`
const languageControl = `<button type="button" class="auth-language" data-auth-language hidden></button>`

// The authentication pages use only these exact public font assets; application bundles remain protected.
const authFontStyles = `<style>
@font-face{font-family:"IBM Plex Sans";src:url(../devlab-font-regular.woff2) format("woff2");font-style:normal;font-weight:400;font-display:swap}
@font-face{font-family:"IBM Plex Sans";src:url(../devlab-font-semibold.woff2) format("woff2");font-style:normal;font-weight:600;font-display:swap}
@font-face{font-family:"IBM Plex Sans Arabic";src:url(../devlab-arabic-regular.woff2) format("woff2");font-style:normal;font-weight:400;font-display:swap}
@font-face{font-family:"IBM Plex Sans Arabic";src:url(../devlab-arabic-semibold.woff2) format("woff2");font-style:normal;font-weight:600;font-display:swap}
html[lang="ar"] body{font-family:"IBM Plex Sans Arabic",system-ui,sans-serif}
</style>`

const appearanceStyles = `<style>
header{display:flex;align-items:center;justify-content:space-between;gap:1rem}header img{background:#fff;padding:.25rem}
.auth-brand{display:flex;align-items:center;gap:.75rem;color:#252133;text-decoration:none}.auth-brand img{width:48px;height:48px;padding:0;background:transparent}.auth-brand span{display:grid;gap:.1rem}.auth-brand strong{font-size:1.05rem;white-space:nowrap}.auth-brand small{color:#666477;font-size:.75rem}
.auth-controls{display:flex;align-items:center;gap:.65rem}.auth-language{width:auto;margin:0;border:1px solid #b3b3b3;border-radius:7px;padding:.45rem .65rem;background:#fff;color:#252133;font:inherit;cursor:pointer}.auth-language:hover{background:#f2f0f5}.auth-language:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}.auth-language[hidden]{display:none}
.auth-appearance{display:flex;align-items:center;gap:.5rem;margin:0;color:#5c5c64;font-size:.875rem;font-weight:500}
.auth-appearance select{width:auto;min-width:6rem;border:1px solid #b3b3b3;border-radius:7px;padding:.45rem .55rem;background:#fff;color:#1a1a1a;font:inherit}
.auth-appearance select:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}
html[data-bs-theme="dark"] body{background:#17131c;color:#f3f3f3}
html[data-bs-theme="dark"] header,html[data-bs-theme="dark"] .form-panel,html[data-bs-theme="dark"] .signed-out-panel{background:#241e2b;border-color:#4b4354}
html[data-bs-theme="dark"] .auth-brand{color:#f3f3f3}html[data-bs-theme="dark"] .auth-brand small{color:#c4c0ca}
html[data-bs-theme="dark"] .intro p,html[data-bs-theme="dark"] .form-panel p,html[data-bs-theme="dark"] .signed-out-panel p,html[data-bs-theme="dark"] .auth-appearance{color:#c4c0ca}
html[data-bs-theme="dark"] .channels span{background:#383041;border-color:#4b4354;color:#ede1f6}
html[data-bs-theme="dark"] input,html[data-bs-theme="dark"] .auth-appearance select{background:#211f24;border-color:#766b80;color:#f3f3f3}
html[data-bs-theme="dark"] .auth-language{background:#211f24;border-color:#766b80;color:#f3f3f3}html[data-bs-theme="dark"] .auth-language:hover{background:#383041}
html[data-bs-theme="dark"] .form-panel .error{color:#ffb4b4}
@media(max-width:400px){header{flex-wrap:wrap;gap:.65rem}.auth-brand{flex-basis:100%}.auth-controls{margin-inline-start:auto}.auth-appearance span{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}}
@media(max-width:520px){.auth-brand small{display:none}.auth-brand{gap:.5rem}.auth-brand img{width:40px;height:40px}.auth-controls{gap:.4rem}}
</style>`
