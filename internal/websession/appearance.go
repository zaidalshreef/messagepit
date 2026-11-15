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
.auth-brand{display:flex;align-items:center;gap:.75rem;color:#1a1a1a;text-decoration:none}.auth-brand img{width:48px;height:48px;padding:0;background:transparent}.auth-brand span{display:grid;gap:.1rem}.auth-brand strong{font-size:1.05rem;white-space:nowrap}.auth-brand small{color:#5f6c67;font-size:.75rem}
.auth-controls{display:flex;align-items:center;gap:.65rem}.auth-language{width:auto;margin:0;border:1px solid #b3b3b3;border-radius:7px;padding:.45rem .65rem;background:#fff;color:#1a1a1a;font:inherit;cursor:pointer}.auth-language:hover{background:#e4f4ef}.auth-language:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}.auth-language[hidden]{display:none}
.auth-appearance{display:flex;align-items:center;gap:.5rem;margin:0;color:#5c5c64;font-size:.875rem;font-weight:500}
.auth-appearance select{width:auto;min-width:6rem;border:1px solid #b3b3b3;border-radius:7px;padding:.45rem .55rem;background:#fff;color:#1a1a1a;font:inherit}
.auth-appearance select:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}
body{background:#f5f7f6;color:#1a1a1a}header,.form-panel,.signed-out-panel{border-color:#dce3df}
.intro{background:#e4f4ef;color:#1a1a1a}.intro p{color:#4d6058}.intro h1::before{background:#008477}
.channels span{background:#fff;border:1px solid #bddfd4;color:#005e54}
.form-panel p,.signed-out-panel p,.auth-appearance{color:#5f6c67}.form-panel .error{color:#a21c24}
.form-panel button,.signed-out-panel a{background:#006b60;color:#fff}.form-panel button:hover,.signed-out-panel a:hover{background:#00564e}
html[data-bs-theme="dark"] body{background:#1a1a1a;color:#e6e6e6}
html[data-bs-theme="dark"] header,html[data-bs-theme="dark"] .form-panel,html[data-bs-theme="dark"] .signed-out-panel{background:#242725;border-color:#4b514f}
html[data-bs-theme="dark"] .intro{background:#202a27;color:#fff}
html[data-bs-theme="dark"] .intro h1::before{background:#66ded0}
html[data-bs-theme="dark"] .auth-brand{color:#e6e6e6}html[data-bs-theme="dark"] .auth-brand small{color:#b3b3b3}
html[data-bs-theme="dark"] .intro p,html[data-bs-theme="dark"] .form-panel p,html[data-bs-theme="dark"] .signed-out-panel p,html[data-bs-theme="dark"] .auth-appearance{color:#b3b3b3}
html[data-bs-theme="dark"] .channels span{background:#293d39;border-color:#4b514f;color:#e6e6e6}
html[data-bs-theme="dark"] input,html[data-bs-theme="dark"] .auth-appearance select{background:#1a1a1a;border-color:#71817c;color:#e6e6e6}
html[data-bs-theme="dark"] .auth-language{background:#1a1a1a;border-color:#71817c;color:#e6e6e6}html[data-bs-theme="dark"] .auth-language:hover{background:#293d39}
html[data-bs-theme="dark"] .form-panel button,html[data-bs-theme="dark"] .signed-out-panel a{background:#1ad9c7;color:#102420}
html[data-bs-theme="dark"] .form-panel button:hover,html[data-bs-theme="dark"] .signed-out-panel a:hover{background:#66d6c7}
html[data-bs-theme="dark"] :focus-visible{outline-color:#66d6c7}
html[data-bs-theme="dark"] .form-panel .error{color:#ffb4b4}
@media(max-width:400px){header{flex-wrap:wrap;gap:.65rem}.auth-brand{flex-basis:100%}.auth-controls{margin-inline-start:auto}.auth-appearance span{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}}
@media(max-width:520px){.auth-brand small{display:none}.auth-brand{gap:.5rem}.auth-brand img{width:40px;height:40px}.auth-controls{gap:.4rem}}
</style>`
