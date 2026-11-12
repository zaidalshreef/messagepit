package websession

const appearanceControl = `<label class="auth-appearance"><span>Appearance</span><select data-devlab-theme-select aria-label="Appearance"><option value="auto">System</option><option value="light">Light</option><option value="dark">Dark</option></select></label>`

const appearanceStyles = `<style>
header{display:flex;align-items:center;justify-content:space-between;gap:1rem}header img{background:#fff;padding:.25rem}
.auth-appearance{display:flex;align-items:center;gap:.5rem;margin:0;color:#5c5c64;font-size:.875rem;font-weight:500}
.auth-appearance select{width:auto;min-width:6rem;border:1px solid #b3b3b3;border-radius:7px;padding:.45rem .55rem;background:#fff;color:#1a1a1a;font:inherit}
.auth-appearance select:focus-visible{outline:3px solid #0e8e9a;outline-offset:2px}
html[data-bs-theme="dark"] body{background:#17131c;color:#f3f3f3}
html[data-bs-theme="dark"] header,html[data-bs-theme="dark"] .form-panel,html[data-bs-theme="dark"] .signed-out-panel{background:#241e2b;border-color:#4b4354}
html[data-bs-theme="dark"] .intro p,html[data-bs-theme="dark"] .form-panel p,html[data-bs-theme="dark"] .signed-out-panel p,html[data-bs-theme="dark"] .auth-appearance{color:#c4c0ca}
html[data-bs-theme="dark"] .channels span{background:#383041;border-color:#4b4354;color:#ede1f6}
html[data-bs-theme="dark"] input,html[data-bs-theme="dark"] .auth-appearance select{background:#211f24;border-color:#766b80;color:#f3f3f3}
html[data-bs-theme="dark"] .form-panel .error{color:#ffb4b4}
@media(max-width:400px){.auth-appearance span{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}}
</style>`
