const fs = require('fs');
const path = require('path');

function hexToRgb(hex) {
    hex = hex.replace('#', '').trim();
    if (hex.length === 3) {
        hex = hex.split('').map(c => c + c).join('');
    }
    return {
        r: parseInt(hex.substring(0, 2), 16),
        g: parseInt(hex.substring(2, 4), 16),
        b: parseInt(hex.substring(4, 6), 16)
    };
}

function luminance(r, g, b) {
    const a = [r, g, b].map(function (v) {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return a[0] * 0.2126 + a[1] * 0.7152 + a[2] * 0.0722;
}

function contrastRatio(hex1, hex2) {
    const rgb1 = hexToRgb(hex1);
    const rgb2 = hexToRgb(hex2);
    const lum1 = luminance(rgb1.r, rgb1.g, rgb1.b);
    const lum2 = luminance(rgb2.r, rgb2.g, rgb2.b);
    const brightest = Math.max(lum1, lum2);
    const darkest = Math.min(lum1, lum2);
    return (brightest + 0.05) / (darkest + 0.05);
}

function normalizeStr(s) {
    return s.replace(/\s+/g, ' ').replace(/[^\w]/g, '').toLowerCase();
}

async function run() {
    let failed = false;

    // 1. Check colors in theme.css
    const themePath = path.join('D:', 'NodeHive', 'web', 'packages', 'ui', 'src', 'theme.css');
    const themeContent = fs.readFileSync(themePath, 'utf8');
    
    function extractColor(name) {
        const regex = new RegExp(`--${name}:\\s*(#[0-9a-fA-F]{3,6})`);
        const match = themeContent.match(regex);
        return match ? match[1] : null;
    }

    const canvas = extractColor('color-canvas');
    if (!canvas) {
        console.error("Could not find --color-canvas in theme.css");
        failed = true;
    } else {
        const colorsToCheck = [
            'color-ink', 'color-muted',
            'color-amber-ink', 'color-ok', 'color-warn', 'color-danger'
        ];
        
        for (const name of colorsToCheck) {
            const hex = extractColor(name);
            if (!hex) {
                console.error(`Could not find --${name} in theme.css`);
                failed = true;
                continue;
            }
            const ratio = contrastRatio(hex, canvas);
            if (ratio < 4.5) {
                console.error(`FAIL: Contrast for ${name} (${hex}) against canvas (${canvas}) is ${ratio.toFixed(2)}:1 (Expected >= 4.5)`);
                failed = true;
            } else {
                console.log(`PASS: ${name} contrast is ${ratio.toFixed(2)}:1`);
            }
        }
    }

    // 2. Check HTML content
    const htmlPath = path.join('D:', 'NodeHive', 'site', 'start-hosting', 'index.html');
    const htmlContent = fs.readFileSync(htmlPath, 'utf8');

    const canaries = [
        "Know the Windows isolation status",
        "proven on Linux",
        "not yet verified",
        "Home edition cannot enable Hyper-V"
    ];

    for (const canary of canaries) {
        if (!htmlContent.includes(canary)) {
            console.error(`FAIL: Missing canary string: "${canary}"`);
            failed = true;
        } else {
            console.log(`PASS: Found canary "${canary}"`);
        }
    }

    // 3. Linux before Windows
    const linuxIdx = htmlContent.indexOf("Dedicated host");
    const windowsIdx = htmlContent.indexOf("NodeHive Host <span class=\"text-muted\">for Windows");
    
    if (linuxIdx === -1) {
        console.error("FAIL: Missing Linux exact HTML marker");
        failed = true;
    } else if (windowsIdx === -1) {
        console.error("FAIL: Missing Windows exact HTML marker");
        failed = true;
    } else if (linuxIdx > windowsIdx) {
        console.error("FAIL: Linux option appears AFTER Windows option in document order.");
        failed = true;
    } else {
        console.log("PASS: Linux appears before Windows");
    }

    // 4. Honest fine print disclosure
    const finePrintParts = [
        "Honest by design.",
        "Renters run inside a hardware-isolated VM",
        "Network isolation to your home LAN is proven on Linux",
        "on Windows it's implemented in code but not yet verified in live Hyper-V",
        "We won't claim it's closed until we've tested it on real hardware",
        "VM-escape bugs are a rare, industry-wide risk",
        "Customer traffic exits through our gateway, not your IP",
        "If a platform tells you letting strangers use your hardware is completely risk-free, they're lying. We won't."
    ];

    const cleanHtml = normalizeStr(htmlContent);

    let missingFinePrint = false;
    for (const part of finePrintParts) {
        if (!cleanHtml.includes(normalizeStr(part))) {
            console.error(`FAIL: Missing part of fine print: "${part}"`);
            missingFinePrint = true;
        }
    }
    
    if (missingFinePrint) {
        console.error("FAIL: Honest fine print has been modified or is missing.");
        failed = true;
    } else {
        console.log("PASS: Honest fine print is intact");
    }

    if (failed) {
        process.exit(1);
    }
}

run();
