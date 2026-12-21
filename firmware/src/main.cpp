#include <Arduino.h>
#include <SPI.h>
#include <WiFi.h>
#include <WiFiUdp.h>
#include <WiFiClientSecure.h>
#include <ArduinoJson.h>
#include <Adafruit_GFX.h>
#include <sys/time.h>
#include <math.h>
#include <string.h>
#include <esp_system.h>

#include <gdeq/GxEPD2_426_GDEQ0426T82.h>
#include <U8g2_for_Adafruit_GFX.h>

#include "config.h"
#include "hero_font.h"

#ifndef FIRMWARE_VERSION
#define FIRMWARE_VERSION "unknown"
#endif

static constexpr int BAT_SENSE_PIN = 3;
static constexpr int EINK_W = GxEPD2_426_GDEQ0426T82::WIDTH;   // 800
static constexpr int EINK_H = GxEPD2_426_GDEQ0426T82::HEIGHT;  // 480
static constexpr uint16_t WHITE_PX = 1;
static constexpr uint16_t BLACK_PX = 0;

static constexpr int FULL_REFRESH_EVERY_N_CYCLES = 15;
static constexpr int MAX_DISPLAY_TRAINS = 4;
static constexpr int MAX_FORECAST_SLOTS = 3;

// Compact rendered snapshot persisted in RTC memory so we can reconstruct
// the exact previous frame into SSD1677's 0x26 buffer after EPD power-off.
struct DisplaySnapshot {
    bool valid;
    int hour;
    int minute;
    int wday;
    int mday;
    int mon;
    int batteryPct;
    bool usbPowered;
    char station[24];

    int trainCount;
    int trainMinutes[MAX_DISPLAY_TRAINS];
    char trainLine[MAX_DISPLAY_TRAINS][8];
    char trainDest[MAX_DISPLAY_TRAINS][28];

    bool hasWeather;
    int weatherTemp;
    int weatherSymbol;
    int weatherWind;
    int weatherPrecipTenths;
    char weatherLabel[24];

    int laterCount;
    int laterHour[MAX_FORECAST_SLOTS];
    int laterTemp[MAX_FORECAST_SLOTS];
    int laterSymbol[MAX_FORECAST_SLOTS];
};

// Cumulative per-period telemetry persisted in RTC memory and uploaded once
// every TELEMETRY_UPLOAD_INTERVAL_SEC (or immediately on boot/reset/error)
// so normal polls skip backend Firestore writes entirely.
static constexpr uint32_t TELEMETRY_UPLOAD_INTERVAL_SEC = 900;

struct TelemetryAccum {
    uint32_t polls;
    uint32_t wakes;
    uint32_t netFails;
    uint32_t epdFull;
    uint32_t epdPart;
    uint32_t epdSkip;
    uint32_t wifiMs;
    uint32_t httpMs;
    uint32_t epdMs;
    uint32_t awakeMs;
    uint32_t sleepSec;
    int pendingReset;
};

// Cached WiFi association, IP lease, and resolved backend IP persisted in RTC
// memory so deep-sleep wakes skip channel scanning, DHCP, and DNS lookups.
struct NetCache {
    bool wifiValid;
    uint8_t bssid[6];
    int32_t channel;
    uint32_t ip;
    uint32_t gateway;
    uint32_t subnet;
    uint32_t dns1;
    uint32_t dns2;

    bool serverIpValid;
    uint32_t serverIp;
    uint8_t serverIpAge;
};

static constexpr uint8_t SERVER_IP_MAX_AGE = 30;

RTC_DATA_ATTR static int bootCount = 0;
RTC_DATA_ATTR static char cachedPayload[4096] = {0};
RTC_DATA_ATTR static int cyclesUntilNextPoll = 0;
RTC_DATA_ATTR static DisplaySnapshot prevSnapshot = {};
RTC_DATA_ATTR static TelemetryAccum telem = {};
RTC_DATA_ATTR static NetCache netCache = {};

static void getDeviceId(char* dst, size_t dstSize) {
    uint64_t mac = ESP.getEfuseMac();
    snprintf(dst, dstSize, "%02x%02x%02x",
             (unsigned)((mac >> 24) & 0xFF),
             (unsigned)((mac >> 32) & 0xFF),
             (unsigned)((mac >> 40) & 0xFF));
}

static const char* resetReasonName(int reason) {
    switch (reason) {
        case ESP_RST_POWERON:   return "poweron";
        case ESP_RST_EXT:       return "ext";
        case ESP_RST_SW:        return "sw";
        case ESP_RST_PANIC:     return "panic";
        case ESP_RST_INT_WDT:
        case ESP_RST_TASK_WDT:
        case ESP_RST_WDT:       return "wdt";
        case ESP_RST_DEEPSLEEP: return "deepsleep";
        case ESP_RST_BROWNOUT:  return "brownout";
        default:                return "other";
    }
}

static void resetTelemetryAccum() {
    telem.polls = 0;
    telem.wakes = 0;
    telem.netFails = 0;
    telem.epdFull = 0;
    telem.epdPart = 0;
    telem.epdSkip = 0;
    telem.wifiMs = 0;
    telem.httpMs = 0;
    telem.epdMs = 0;
    telem.awakeMs = 0;
    telem.sleepSec = 0;
    telem.pendingReset = (int)ESP_RST_DEEPSLEEP;
}

static GxEPD2_426_GDEQ0426T82 epd(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY);
static GFXcanvas1 canvas(EINK_W, EINK_H);
static U8G2_FOR_ADAFRUIT_GFX u8g2;

// =============================================================================
// Battery Monitoring (averaged ADC + non-linear LiPo discharge curve)
// =============================================================================

static float readBatteryVoltage() {
    analogReadResolution(12);
    analogSetPinAttenuation(BAT_SENSE_PIN, ADC_11db);

    // Warm up ADC mux
    analogReadMilliVolts(BAT_SENSE_PIN);
    analogReadMilliVolts(BAT_SENSE_PIN);

    constexpr int SAMPLES = 16;
    uint32_t sum = 0;
    uint32_t minVal = UINT32_MAX;
    uint32_t maxVal = 0;

    for (int i = 0; i < SAMPLES; i++) {
        uint32_t mv = analogReadMilliVolts(BAT_SENSE_PIN);
        sum += mv;
        if (mv < minVal) minVal = mv;
        if (mv > maxVal) maxVal = mv;
        delay(1);
    }

    // Trimmed mean (drop highest and lowest sample) with 1:1 voltage divider
    float avgMv = (float)(sum - minVal - maxVal) / (SAMPLES - 2);
    return (avgMv * 2.0f) / 1000.0f;
}

static int calculateBatteryPercentage(float v) {
    struct Point { float v; int pct; };
    static constexpr Point curve[] = {
        { 4.18f, 100 },
        { 4.08f,  90 },
        { 3.98f,  80 },
        { 3.88f,  65 },
        { 3.80f,  50 },
        { 3.74f,  35 },
        { 3.68f,  20 },
        { 3.58f,  10 },
        { 3.30f,   0 },
    };

    if (v >= curve[0].v) return 100;
    constexpr int n = sizeof(curve) / sizeof(curve[0]);
    if (v <= curve[n - 1].v) return 0;

    for (int i = 0; i < n - 1; i++) {
        if (v >= curve[i + 1].v) {
            float t = (v - curve[i + 1].v) / (curve[i].v - curve[i + 1].v);
            return curve[i + 1].pct + (int)roundf(t * (curve[i].pct - curve[i + 1].pct));
        }
    }
    return 0;
}

// =============================================================================
// Snapshot Building
// =============================================================================

static void copyStr(char* dst, size_t dstSize, const char* src) {
    if (!src) {
        dst[0] = '\0';
        return;
    }
    strncpy(dst, src, dstSize - 1);
    dst[dstSize - 1] = '\0';
}

static DisplaySnapshot buildSnapshot(JsonDocument& doc, time_t now, float vBat, int pBat) {
    DisplaySnapshot s;
    memset(&s, 0, sizeof(s));
    s.valid = true;

    struct tm tm;
    localtime_r(&now, &tm);
    s.hour = tm.tm_hour;
    s.minute = tm.tm_min;
    s.wday = tm.tm_wday;
    s.mday = tm.tm_mday;
    s.mon = tm.tm_mon;

    s.usbPowered = (vBat < 2.50f);
    s.batteryPct = s.usbPowered ? 100 : pBat;
    copyStr(s.station, sizeof(s.station), doc["station"] | "Bagarmossen");

    JsonArray northbound = doc["northbound"].as<JsonArray>();
    for (JsonObject dep : northbound) {
        if (s.trainCount >= MAX_DISPLAY_TRAINS) break;
        int64_t ts = dep["departure"].as<int64_t>();
        int mins = (int)((ts - (int64_t)now) / 60);
        if (mins < 0) continue;

        int i = s.trainCount++;
        s.trainMinutes[i] = mins;
        copyStr(s.trainLine[i], sizeof(s.trainLine[i]), dep["line"] | "17");
        copyStr(s.trainDest[i], sizeof(s.trainDest[i]), dep["destination"] | "");
    }

    JsonObject w = doc["weather"].as<JsonObject>();
    if (!w.isNull()) {
        s.hasWeather = true;
        s.weatherTemp = w["temp"] | 0;
        s.weatherSymbol = w["symbol"] | 0;
        s.weatherWind = w["wind"] | 0;
        s.weatherPrecipTenths = (int)roundf((w["precip"] | 0.0f) * 10.0f);
        copyStr(s.weatherLabel, sizeof(s.weatherLabel), w["label"] | "");

        JsonArray later = w["later"].as<JsonArray>();
        for (JsonObject slot : later) {
            if (s.laterCount >= MAX_FORECAST_SLOTS) break;
            int i = s.laterCount++;
            s.laterHour[i] = slot["hour"] | 0;
            s.laterTemp[i] = slot["temp"] | 0;
            s.laterSymbol[i] = slot["symbol"] | 0;
        }
    }

    return s;
}

// =============================================================================
// Drawing Helpers (Swiss Minimal 800x480 1-bit layout)
// =============================================================================

static void drawThickLine(int x0, int y0, int x1, int y1, int thickness, uint16_t color) {
    if (thickness <= 1) {
        canvas.drawLine(x0, y0, x1, y1, color);
        return;
    }
    int r = thickness / 2;
    int steps = max(abs(x1 - x0), abs(y1 - y0));
    if (steps == 0) {
        canvas.fillCircle(x0, y0, r, color);
        return;
    }
    for (int i = 0; i <= steps; i++) {
        int x = x0 + (x1 - x0) * i / steps;
        int y = y0 + (y1 - y0) * i / steps;
        canvas.fillCircle(x, y, r, color);
    }
}

static void drawCloudShape(int cx, int cy, float s) {
    int rLeft = max(3, (int)roundf(9 * s));
    int rMid  = max(4, (int)roundf(12 * s));
    int rRight = max(3, (int)roundf(9 * s));
    int stroke = max(2, (int)roundf(2.6f * s));

    int lx = cx - (int)roundf(13 * s), ly = cy - (int)roundf(1 * s);
    int mx = cx + (int)roundf(2 * s),  my = cy - (int)roundf(8 * s);
    int rx = cx + (int)roundf(15 * s), ry = cy - (int)roundf(1 * s);
    int baseY = cy + (int)roundf(8 * s);

    // Outer black silhouette
    canvas.fillCircle(lx, ly, rLeft, BLACK_PX);
    canvas.fillCircle(mx, my, rMid, BLACK_PX);
    canvas.fillCircle(rx, ry, rRight, BLACK_PX);
    canvas.fillRect(lx, ly, rx - lx, baseY - ly + 1, BLACK_PX);

    // Inner white cutout to produce crisp uniform outline
    if (rLeft > stroke && rMid > stroke) {
        canvas.fillCircle(lx, ly, rLeft - stroke, WHITE_PX);
        canvas.fillCircle(mx, my, rMid - stroke, WHITE_PX);
        canvas.fillCircle(rx, ry, rRight - stroke, WHITE_PX);
        canvas.fillRect(lx, ly, rx - lx, baseY - ly + 1 - stroke, WHITE_PX);
    }
}

static void drawSunShape(int cx, int cy, int r, float s) {
    int stroke = max(2, (int)roundf(2.6f * s));
    canvas.fillCircle(cx, cy, r, BLACK_PX);
    if (r > stroke) canvas.fillCircle(cx, cy, r - stroke, WHITE_PX);

    int r1 = r + (int)roundf(4 * s);
    int r2 = r + (int)roundf(10 * s);
    for (int i = 0; i < 8; i++) {
        float a = i * (float)M_PI / 4.0f;
        int x0 = cx + (int)roundf(cosf(a) * r1);
        int y0 = cy + (int)roundf(sinf(a) * r1);
        int x1 = cx + (int)roundf(cosf(a) * r2);
        int y1 = cy + (int)roundf(sinf(a) * r2);
        drawThickLine(x0, y0, x1, y1, stroke, BLACK_PX);
    }
}

static void drawWeatherIcon(int cx, int cy, int size, int symbol) {
    float s = size / 64.0f;
    int stroke = max(2, (int)roundf(2.6f * s));

    if (symbol <= 2) {
        drawSunShape(cx, cy, max(4, (int)roundf(13 * s)), s);
    } else if (symbol <= 4) {
        drawSunShape(cx + (int)roundf(10 * s), cy - (int)roundf(10 * s), max(3, (int)roundf(8 * s)), s * 0.85f);
        drawCloudShape(cx - (int)roundf(4 * s), cy + (int)roundf(6 * s), s * 0.92f);
    } else if (symbol <= 6) {
        if (symbol == 6) {
            drawCloudShape(cx + (int)roundf(6 * s), cy - (int)roundf(6 * s), s * 0.78f);
        }
        drawCloudShape(cx - (int)roundf(2 * s), cy + (int)roundf(4 * s), s);
    } else if (symbol == 7) {
        // Fog
        const int dys[] = { -10, 0, 10 };
        for (int dy : dys) {
            int w = (dy == 0) ? 20 : 15;
            int y = cy + (int)roundf(dy * s);
            canvas.fillRect(cx - (int)roundf(w * s), y - stroke / 2, (int)roundf(2 * w * s), stroke, BLACK_PX);
        }
    } else if (symbol == 11 || symbol == 21) {
        // Thunder
        drawCloudShape(cx, cy - (int)roundf(8 * s), s * 0.92f);
        drawThickLine(cx + (int)roundf(2 * s), cy + (int)roundf(3 * s),
                      cx - (int)roundf(5 * s), cy + (int)roundf(14 * s), stroke, BLACK_PX);
        drawThickLine(cx - (int)roundf(5 * s), cy + (int)roundf(14 * s),
                      cx + (int)roundf(2 * s), cy + (int)roundf(14 * s), stroke, BLACK_PX);
        drawThickLine(cx + (int)roundf(2 * s), cy + (int)roundf(14 * s),
                      cx - (int)roundf(4 * s), cy + (int)roundf(24 * s), stroke, BLACK_PX);
    } else if ((symbol >= 8 && symbol <= 10) || (symbol >= 18 && symbol <= 20)) {
        // Rain
        drawCloudShape(cx, cy - (int)roundf(8 * s), s * 0.92f);
        const int dxs[] = { -11, 0, 11 };
        for (int dx : dxs) {
            drawThickLine(cx + (int)roundf(dx * s), cy + (int)roundf(8 * s),
                          cx + (int)roundf((dx - 4) * s), cy + (int)roundf(19 * s), stroke, BLACK_PX);
        }
    } else {
        // Snow / sleet
        drawCloudShape(cx, cy - (int)roundf(8 * s), s * 0.92f);
        int dotR = max(2, (int)roundf(2.8f * s));
        const int dxs[] = { -11, 0, 11 };
        for (int dx : dxs) {
            canvas.fillCircle(cx + (int)roundf(dx * s), cy + (int)roundf(14 * s), dotR, BLACK_PX);
        }
        if (symbol >= 15) {
            canvas.fillCircle(cx - (int)roundf(6 * s), cy + (int)roundf(22 * s), max(1, dotR - 1), BLACK_PX);
            canvas.fillCircle(cx + (int)roundf(6 * s), cy + (int)roundf(22 * s), max(1, dotR - 1), BLACK_PX);
        }
    }
}

static void drawBatteryWidget(int rightX, int centerY, int pct, bool usbPowered) {
    constexpr int bodyW = 34;
    constexpr int bodyH = 16;
    constexpr int nubW  = 3;
    constexpr int nubH  = 8;
    int bx = rightX - bodyW - nubW;
    int by = centerY - bodyH / 2;

    canvas.drawRect(bx, by, bodyW, bodyH, BLACK_PX);
    canvas.drawRect(bx + 1, by + 1, bodyW - 2, bodyH - 2, BLACK_PX);
    canvas.fillRect(bx + bodyW, centerY - nubH / 2, nubW, nubH, BLACK_PX);

    int clamped = constrain(pct, 0, 100);
    int fillW = ((bodyW - 6) * clamped) / 100;
    if (fillW > 0) {
        canvas.fillRect(bx + 3, by + 3, fillW, bodyH - 6, BLACK_PX);
    }

    char label[12];
    if (usbPowered) {
        strcpy(label, "USB");
    } else {
        snprintf(label, sizeof(label), "%d%%", clamped);
    }
    u8g2.setFont(u8g2_font_helvB14_te);
    int tw = u8g2.getUTF8Width(label);
    u8g2.setCursor(bx - 10 - tw, centerY + 6);
    u8g2.print(label);
}

static int drawHeroText(int x, int baselineY, const char* text) {
    int curX = x;
    for (const char* p = text; *p; p++) {
        const HeroGlyph* g = findHeroGlyph(*p);
        if (!g) continue;
        canvas.drawBitmap(curX + g->left, baselineY - g->top, g->bitmap, g->w, g->h, BLACK_PX);
        curX += g->advance;
    }
    return curX - x;
}

static const char* shortDestination(const char* dest) {
    if (strcmp(dest, "Hässelby strand") == 0) return "Hässelby";
    return dest;
}

static void renderSnapshot(const DisplaySnapshot& s) {
    static const char* DAYS[] = { "Sön", "Mån", "Tis", "Ons", "Tor", "Fre", "Lör" };
    static const char* MONTHS[] = { "jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec" };

    constexpr int pad = 34;

    canvas.fillScreen(WHITE_PX);
    u8g2.setForegroundColor(BLACK_PX);
    u8g2.setBackgroundColor(WHITE_PX);

    // 1. Top metadata bar
    char timeBuf[8];
    snprintf(timeBuf, sizeof(timeBuf), "%02d:%02d", s.hour, s.minute);
    u8g2.setFont(u8g2_font_helvB18_te);
    u8g2.setCursor(pad, 44);
    u8g2.print(timeBuf);
    int timeW = u8g2.getUTF8Width(timeBuf);

    char metaBuf[64];
    int wd = (s.wday >= 0 && s.wday < 7) ? s.wday : 0;
    int mo = (s.mon >= 0 && s.mon < 12) ? s.mon : 0;
    snprintf(metaBuf, sizeof(metaBuf), "  ·  %s %d %s  ·  %s", DAYS[wd], s.mday, MONTHS[mo], s.station);
    u8g2.setFont(u8g2_font_helvR18_te);
    u8g2.setCursor(pad + timeW, 44);
    u8g2.print(metaBuf);

    drawBatteryWidget(EINK_W - pad, 36, s.batteryPct, s.usbPowered);

    // 2. Hero countdown (left) + stacked upcoming departures (right)
    if (s.trainCount > 0) {
        int firstMin = s.trainMinutes[0];
        if (firstMin == 0) {
            drawHeroText(pad - 8, 286, "Nu");
        } else {
            char numBuf[12];
            snprintf(numBuf, sizeof(numBuf), "%d", firstMin);
            int numW = drawHeroText(pad - 8, 286, numBuf);

            u8g2.setFont(u8g2_font_fub35_tr);
            u8g2.setCursor(pad + numW + 8, 286);
            u8g2.print("min");
        }

        char subBuf[64];
        snprintf(subBuf, sizeof(subBuf), "T-bana %s mot %s", s.trainLine[0], s.trainDest[0]);
        u8g2.setFont(u8g2_font_helvR24_te);
        u8g2.setCursor(pad, 344);
        u8g2.print(subBuf);

        // Right column: KOMMANDE
        int rx = EINK_W - pad;
        u8g2.setFont(u8g2_font_helvB12_te);
        const char* upcomingHeader = "KOMMANDE";
        u8g2.setCursor(rx - u8g2.getUTF8Width(upcomingHeader), 104);
        u8g2.print(upcomingHeader);

        int sy = 158;
        for (int i = 1; i < s.trainCount && i < MAX_DISPLAY_TRAINS; i++) {
            char tBuf[16];
            if (s.trainMinutes[i] == 0) {
                strcpy(tBuf, "Nu");
            } else {
                snprintf(tBuf, sizeof(tBuf), "%d min", s.trainMinutes[i]);
            }
            u8g2.setFont(u8g2_font_fub30_tr);
            u8g2.setCursor(rx - u8g2.getUTF8Width(tBuf), sy);
            u8g2.print(tBuf);

            const char* dest = shortDestination(s.trainDest[i]);
            u8g2.setFont(u8g2_font_helvR14_te);
            u8g2.setCursor(rx - u8g2.getUTF8Width(dest), sy + 24);
            u8g2.print(dest);

            sy += 74;
        }
    } else {
        u8g2.setFont(u8g2_font_helvB24_te);
        u8g2.setCursor(pad, 224);
        u8g2.print("Inga avgångar just nu");

        u8g2.setFont(u8g2_font_helvR18_te);
        u8g2.setCursor(pad, 266);
        u8g2.print("Linje 17 norrut · Bagarmossen");
    }

    // 3. Bottom weather strip (y = 372..480)
    canvas.fillRect(pad, 371, EINK_W - pad * 2, 2, BLACK_PX);

    if (s.hasWeather) {
        // Left: current weather
        drawWeatherIcon(pad + 28, 424, 52, s.weatherSymbol);

        char tempBuf[12];
        snprintf(tempBuf, sizeof(tempBuf), "%d°", s.weatherTemp);
        u8g2.setFont(u8g2_font_fub35_tf);
        u8g2.setCursor(pad + 70, 439);
        u8g2.print(tempBuf);
        int tempW = u8g2.getUTF8Width(tempBuf);

        char labelBuf[28];
        copyStr(labelBuf, sizeof(labelBuf), s.weatherLabel);
        if (labelBuf[0] >= 'a' && labelBuf[0] <= 'z') {
            labelBuf[0] -= ('a' - 'A');
        }

        int metaX = pad + 82 + tempW;
        u8g2.setFont(u8g2_font_helvB18_te);
        u8g2.setCursor(metaX, 418);
        u8g2.print(labelBuf);

        char windBuf[32];
        if (s.weatherPrecipTenths > 0) {
            snprintf(windBuf, sizeof(windBuf), "%d m/s · %d.%d mm",
                     s.weatherWind, s.weatherPrecipTenths / 10, s.weatherPrecipTenths % 10);
        } else {
            snprintf(windBuf, sizeof(windBuf), "%d m/s", s.weatherWind);
        }
        u8g2.setFont(u8g2_font_helvR14_te);
        u8g2.setCursor(metaX, 444);
        u8g2.print(windBuf);

        // Right: 3 forecast columns
        if (s.laterCount > 0) {
            constexpr int dividerX = 418;
            canvas.drawFastVLine(dividerX, 390, 68, BLACK_PX);

            int startX = dividerX + 16;
            int colW = (EINK_W - pad - startX) / s.laterCount;

            for (int i = 0; i < s.laterCount; i++) {
                int cx = startX + i * colW + colW / 2;

                char hourBuf[8];
                snprintf(hourBuf, sizeof(hourBuf), "%02d:00", s.laterHour[i]);
                u8g2.setFont(u8g2_font_helvB14_te);
                u8g2.setCursor(cx - u8g2.getUTF8Width(hourBuf) / 2, 408);
                u8g2.print(hourBuf);

                char slotTempBuf[10];
                snprintf(slotTempBuf, sizeof(slotTempBuf), "%d°", s.laterTemp[i]);
                u8g2.setFont(u8g2_font_helvB18_te);
                int tw = u8g2.getUTF8Width(slotTempBuf);
                constexpr int iconSize = 26;
                constexpr int gap = 6;
                int rowLeft = cx - (iconSize + gap + tw) / 2;

                drawWeatherIcon(rowLeft + iconSize / 2, 439, iconSize, s.laterSymbol[i]);
                u8g2.setCursor(rowLeft + iconSize + gap, 447);
                u8g2.print(slotTempBuf);
            }
        }
    }
}

// =============================================================================
// Clean SSD1677 E-Ink Refresh (zero double-refresh, true differential partial)
// =============================================================================

static void epdWriteCommand(uint8_t cmd, const uint8_t* data, size_t len) {
    SPI.beginTransaction(SPISettings(4000000, MSBFIRST, SPI_MODE0));
    digitalWrite(EPD_DC, LOW);
    digitalWrite(EPD_CS, LOW);
    SPI.transfer(cmd);
    digitalWrite(EPD_CS, HIGH);
    digitalWrite(EPD_DC, HIGH);
    if (len > 0) {
        digitalWrite(EPD_CS, LOW);
        for (size_t i = 0; i < len; i++) {
            SPI.transfer(data[i]);
        }
        digitalWrite(EPD_CS, HIGH);
    }
    SPI.endTransaction();
}

static void epdWaitBusy(unsigned long timeoutMs = 8000) {
    unsigned long start = millis();
    while (digitalRead(EPD_BUSY) == HIGH && (millis() - start) < timeoutMs) {
        delay(5);
    }
    Serial.printf("EPD busy wait: %lu ms (busy=%d)\n", millis() - start, digitalRead(EPD_BUSY));
}

static void epdFullRefreshSinglePass() {
    // High-contrast full refresh using the panel's real temperature sensor (0xF7),
    // avoiding GxEPD2's washed-out useFastFullUpdate (0xD7) and avoiding double refreshes.
    const uint8_t ctrl1[] = { 0x40, 0x00 };
    const uint8_t ctrl2[] = { 0xF7 };
    epdWriteCommand(0x21, ctrl1, sizeof(ctrl1));
    epdWriteCommand(0x22, ctrl2, sizeof(ctrl2));
    epdWriteCommand(0x20, nullptr, 0);
    delay(20);
    epdWaitBusy();
}

static void updateDisplay(const DisplaySnapshot& cur, bool doFullRefresh) {
    if (!canvas.getBuffer()) {
        Serial.println("ERROR: canvas framebuffer allocation failed!");
        return;
    }

    pinMode(EPD_PWR, OUTPUT);
    digitalWrite(EPD_PWR, HIGH);
    delay(50);

    // Configure SPI BEFORE epd.init() so epd.init() reclaims EPD_CS/EPD_RST as GPIO outputs.
    SPI.begin(EPD_SCK, -1, EPD_MOSI, EPD_CS);
    epd.init(115200, false, 10, false);
    u8g2.begin(canvas);

    if (doFullRefresh || !prevSnapshot.valid) {
        Serial.println("Rendering full refresh (0xF7 single pass)");
        renderSnapshot(cur);
        epd.writeImageForFullRefresh(canvas.getBuffer(), 0, 0, EINK_W, EINK_H);
        epdFullRefreshSinglePass();
    } else {
        Serial.println("Rendering differential partial refresh (0x26 prev -> 0x24 new -> 0xFC)");
        // Reconstruct previous frame into SSD1677's 0x26 buffer (lost while EPD_PWR was LOW)
        renderSnapshot(prevSnapshot);
        epd.writeImageAgain(canvas.getBuffer(), 0, 0, EINK_W, EINK_H);

        // Write new frame into 0x24 and run ONE genuine differential partial update
        renderSnapshot(cur);
        epd.writeImage(canvas.getBuffer(), 0, 0, EINK_W, EINK_H);
        epd.refresh(true);
    }

    epd.hibernate();
    digitalWrite(EPD_PWR, LOW);
}

// =============================================================================
// Networking & Time Sync
// =============================================================================

static void syncSystemTime(JsonDocument& doc) {
    int64_t serverTime = doc["server_time"].as<int64_t>();
    if (serverTime > 0) {
        struct timeval tv = { .tv_sec = (time_t)serverTime, .tv_usec = 0 };
        settimeofday(&tv, nullptr);
    }
}

static bool waitForWiFi(uint32_t timeoutMs) {
    unsigned long start = millis();
    while (WiFi.status() != WL_CONNECTED && (millis() - start) < timeoutMs) {
        delay(20);
    }
    return WiFi.status() == WL_CONNECTED;
}

static bool connectToWiFi(bool& usedFastPath) {
    usedFastPath = false;
    WiFi.persistent(false);
    WiFi.setAutoReconnect(false);
    WiFi.mode(WIFI_STA);
    // Disable DTIM modem sleep during our brief ~1s burst so TLS/HTTP packets
    // aren't delayed by 100-300ms AP beacon intervals.
    WiFi.setSleep(false);

    if (netCache.wifiValid) {
        WiFi.config(IPAddress(netCache.ip), IPAddress(netCache.gateway),
                    IPAddress(netCache.subnet), IPAddress(netCache.dns1),
                    IPAddress(netCache.dns2));
        WiFi.begin(WIFI_SSID, WIFI_PASSWORD, netCache.channel, netCache.bssid, true);
        if (waitForWiFi(4000)) {
            usedFastPath = true;
            // Warm the gateway ARP entry before TCP SYN so static-IP wakes
            // don't drop SYN #1 and hit lwIP's 3-second retransmit timeout.
            WiFiUDP arpProbe;
            if (arpProbe.beginPacket(IPAddress(netCache.gateway), 9)) {
                arpProbe.write((uint8_t)0);
                arpProbe.endPacket();
            }
            delay(25);
            Serial.printf("WiFi fast reconnect ok! IP: %s\n", WiFi.localIP().toString().c_str());
            return true;
        }
        Serial.println("WiFi fast reconnect failed, falling back to full scan + DHCP");
        netCache.wifiValid = false;
        WiFi.disconnect(false);
        WiFi.config(INADDR_NONE, INADDR_NONE, INADDR_NONE);
    }

    Serial.printf("Connecting to %s...\n", WIFI_SSID);
    WiFi.begin(WIFI_SSID, WIFI_PASSWORD);
    if (!waitForWiFi(12000)) {
        Serial.println("WiFi connection failed!");
        return false;
    }

    const uint8_t* bssid = WiFi.BSSID();
    if (bssid) {
        memcpy(netCache.bssid, bssid, sizeof(netCache.bssid));
        netCache.channel = WiFi.channel();
        netCache.ip = (uint32_t)WiFi.localIP();
        netCache.gateway = (uint32_t)WiFi.gatewayIP();
        netCache.subnet = (uint32_t)WiFi.subnetMask();
        netCache.dns1 = (uint32_t)WiFi.dnsIP(0);
        netCache.dns2 = (uint32_t)WiFi.dnsIP(1);
        netCache.wifiValid = true;
    }

    Serial.printf("Connected! IP: %s ch=%d dns=%s,%s\n",
                  WiFi.localIP().toString().c_str(), WiFi.channel(),
                  WiFi.dnsIP(0).toString().c_str(), WiFi.dnsIP(1).toString().c_str());
    return true;
}

static void splitUrl(const char* url, char* host, size_t hostSize, char* path, size_t pathSize) {
    const char* start = strstr(url, "://");
    start = start ? start + 3 : url;
    const char* slash = strchr(start, '/');
    size_t hostLen = slash ? (size_t)(slash - start) : strlen(start);
    if (hostLen >= hostSize) hostLen = hostSize - 1;
    memcpy(host, start, hostLen);
    host[hostLen] = '\0';
    copyStr(path, pathSize, slash ? slash : "/");
}

static bool readHttpLine(WiFiClientSecure& client, char* buf, size_t bufSize, uint32_t deadlineMs) {
    size_t len = 0;
    while ((int32_t)(millis() - deadlineMs) < 0) {
        if (client.available() > 0) {
            int c = client.read();
            if (c < 0) continue;
            if (c == '\n') {
                while (len > 0 && buf[len - 1] == '\r') len--;
                buf[len] = '\0';
                return true;
            }
            if (len + 1 < bufSize) {
                buf[len++] = (char)c;
            }
        } else if (!client.connected()) {
            break;
        } else {
            delay(2);
        }
    }
    buf[len] = '\0';
    return len > 0;
}

static int readHttpBytes(WiFiClientSecure& client, char* dst, size_t maxBytes, int contentLen, uint32_t deadlineMs) {
    size_t total = 0;
    while ((int32_t)(millis() - deadlineMs) < 0) {
        if (contentLen >= 0 && total >= (size_t)contentLen) {
            break;
        }
        int avail = client.available();
        if (avail > 0) {
            size_t want = maxBytes - total;
            if (contentLen >= 0 && (size_t)contentLen - total < want) {
                want = (size_t)contentLen - total;
            }
            if (want == 0) {
                return -1; // Overflowed buffer
            }
            if ((size_t)avail < want) want = (size_t)avail;
            int n = client.read((uint8_t*)(dst + total), want);
            if (n > 0) total += (size_t)n;
        } else if (!client.connected()) {
            break;
        } else {
            delay(2);
        }
    }
    if (contentLen >= 0 && total < (size_t)contentLen) {
        return -1; // Truncated
    }
    dst[total] = '\0';
    return (int)total;
}

static int readChunkedBody(WiFiClientSecure& client, char* dst, size_t maxBytes, uint32_t deadlineMs) {
    size_t total = 0;
    char line[32];
    while (readHttpLine(client, line, sizeof(line), deadlineMs)) {
        long chunkLen = strtol(line, nullptr, 16);
        if (chunkLen <= 0) break;
        if (total + (size_t)chunkLen > maxBytes) return -1;
        int n = readHttpBytes(client, dst + total, maxBytes - total, (int)chunkLen, deadlineMs);
        if (n < 0) return -1;
        total += (size_t)n;
        readHttpLine(client, line, sizeof(line), deadlineMs); // trailing CRLF
    }
    dst[total] = '\0';
    return (int)total;
}

struct NetworkResult {
    bool success;
    uint32_t wifiTotalMs;
    uint32_t httpMs;
};

static NetworkResult fetchDepartures(float vBat, int pBat) {
    uint32_t wifiStart = millis();
    bool fastWifi = false;
    bool connected = connectToWiFi(fastWifi);
    uint32_t wifiConnMs = millis() - wifiStart;

    if (!connected) {
        WiFi.disconnect(false);
        WiFi.mode(WIFI_OFF);
        return { false, millis() - wifiStart, 0 };
    }

    char host[128];
    char basePath[128];
    splitUrl(BACKEND_URL, host, sizeof(host), basePath, sizeof(basePath));

    bool uploadTelemetry = (
        bootCount == 0 ||
        telem.sleepSec >= TELEMETRY_UPLOAD_INTERVAL_SEC ||
        telem.netFails > 0 ||
        telem.pendingReset != (int)ESP_RST_DEEPSLEEP
    );

    char reqPath[512];
    if (uploadTelemetry) {
        int rssi = WiFi.RSSI();
        char devId[8];
        getDeviceId(devId, sizeof(devId));

        snprintf(
            reqPath, sizeof(reqPath),
            "%s?v_bat=%.2f&p_bat=%d&version=%s&dev=%s&boot=%d&rst=%s&rssi=%d"
            "&wifi_conn_ms=%lu&polls=%lu&wakes=%lu&net_fail=%lu"
            "&epd_full=%lu&epd_part=%lu&epd_skip=%lu"
            "&wifi_ms=%lu&http_ms=%lu&epd_ms=%lu&awake_ms=%lu&sleep_s=%lu",
            basePath, vBat, pBat, FIRMWARE_VERSION, devId, bootCount,
            resetReasonName(telem.pendingReset), rssi,
            (unsigned long)wifiConnMs,
            (unsigned long)telem.polls, (unsigned long)telem.wakes, (unsigned long)telem.netFails,
            (unsigned long)telem.epdFull, (unsigned long)telem.epdPart, (unsigned long)telem.epdSkip,
            (unsigned long)telem.wifiMs, (unsigned long)telem.httpMs,
            (unsigned long)telem.epdMs, (unsigned long)telem.awakeMs,
            (unsigned long)telem.sleepSec
        );
    } else {
        copyStr(reqPath, sizeof(reqPath), basePath);
    }

    uint32_t httpStart = millis();
    IPAddress serverIp;
    bool usedCachedIp = false;
    bool dnsOk = false;

    if (netCache.serverIpValid && netCache.serverIpAge < SERVER_IP_MAX_AGE) {
        serverIp = IPAddress(netCache.serverIp);
        netCache.serverIpAge++;
        usedCachedIp = true;
        dnsOk = true;
    } else if (WiFi.hostByName(host, serverIp)) {
        netCache.serverIp = (uint32_t)serverIp;
        netCache.serverIpValid = true;
        netCache.serverIpAge = 0;
        dnsOk = true;
    }
    uint32_t dnsMs = millis() - httpStart;

    WiFiClientSecure client;
    client.setInsecure();
    client.setTimeout(10);

    uint32_t tlsStart = millis();
    bool tlsOk = dnsOk && client.connect(serverIp, 443, host, nullptr, nullptr, nullptr);
    // If cached IP failed to connect, re-resolve DNS once and retry
    if (!tlsOk && usedCachedIp) {
        netCache.serverIpValid = false;
        if (WiFi.hostByName(host, serverIp)) {
            netCache.serverIp = (uint32_t)serverIp;
            netCache.serverIpValid = true;
            netCache.serverIpAge = 0;
            tlsOk = client.connect(serverIp, 443, host, nullptr, nullptr, nullptr);
        }
    }
    uint32_t tlsMs = millis() - tlsStart;

    uint32_t getStart = millis();
    int code = -1;
    int contentLen = -1;
    bool chunked = false;
    uint32_t deadlineMs = getStart + 10000;

    if (tlsOk) {
        char req[640];
        int reqLen = snprintf(
            req, sizeof(req),
            "GET %s HTTP/1.1\r\n"
            "Host: %s\r\n"
            "User-Agent: Trafik-ESP32\r\n"
            "Accept-Encoding: identity\r\n"
            "Connection: close\r\n\r\n",
            reqPath, host
        );
        if (reqLen > 0 && reqLen < (int)sizeof(req) &&
            client.write((const uint8_t*)req, (size_t)reqLen) == (size_t)reqLen) {
            char line[256];
            if (readHttpLine(client, line, sizeof(line), deadlineMs) &&
                strncmp(line, "HTTP/1.", 7) == 0) {
                const char* sp = strchr(line, ' ');
                if (sp) code = atoi(sp + 1);
                while (readHttpLine(client, line, sizeof(line), deadlineMs) && line[0] != '\0') {
                    if (strncasecmp(line, "Content-Length:", 15) == 0) {
                        contentLen = atoi(line + 15);
                    } else if (strncasecmp(line, "Transfer-Encoding:", 18) == 0 &&
                               strstr(line + 18, "chunked") != nullptr) {
                        chunked = true;
                    }
                }
            }
        }
    }
    uint32_t getMs = millis() - getStart;

    bool success = false;
    uint32_t bodyMs = 0;
    if (code == 200) {
        static char rxBuf[sizeof(cachedPayload)];
        uint32_t bodyStart = millis();
        int n = chunked
            ? readChunkedBody(client, rxBuf, sizeof(rxBuf) - 1, deadlineMs)
            : readHttpBytes(client, rxBuf, sizeof(rxBuf) - 1, contentLen, deadlineMs);
        bodyMs = millis() - bodyStart;
        if (n > 0) {
            memcpy(cachedPayload, rxBuf, (size_t)n + 1);
            success = true;
        } else {
            Serial.printf("HTTP body read failed (len=%d)\n", contentLen);
        }
    } else {
        Serial.printf("HTTP error: code=%d tlsOk=%d\n", code, tlsOk ? 1 : 0);
    }
    uint32_t httpMs = millis() - httpStart;

    client.stop();
    WiFi.disconnect(false);
    WiFi.mode(WIFI_OFF);
    uint32_t wifiTotalMs = millis() - wifiStart;

    Serial.printf("HTTP %d | telem=%d wifi=%lums(fast=%d) dns=%lums(cached=%d) tls=%lums get=%lums body=%lums\n",
                  code, uploadTelemetry ? 1 : 0, (unsigned long)wifiConnMs, fastWifi ? 1 : 0,
                  (unsigned long)dnsMs, usedCachedIp ? 1 : 0,
                  (unsigned long)tlsMs, (unsigned long)getMs, (unsigned long)bodyMs);

    if (success && uploadTelemetry) {
        resetTelemetryAccum();
    }
    return { success, wifiTotalMs, httpMs };
}

// =============================================================================
// Main Deep-Sleep Cycle
// =============================================================================

void setup() {
    uint32_t wakeStartMs = millis();

    Serial.begin(115200);
    esp_reset_reason_t rst = esp_reset_reason();
    if (rst != ESP_RST_DEEPSLEEP || telem.pendingReset == 0) {
        telem.pendingReset = (int)rst;
    }

    Serial.printf("\n=== Trafik Display (Boot: %d, Cycle: %d, Rst: %s, FW: %s) ===\n",
                  bootCount, cyclesUntilNextPoll, resetReasonName(telem.pendingReset), FIRMWARE_VERSION);

    // Read battery ONCE before WiFi or EPD powers on (no load sag)
    float vBat = readBatteryVoltage();
    int pBat = calculateBatteryPercentage(vBat);
    Serial.printf("Battery: %.2fV (%d%%)%s\n", vBat, pBat, vBat < 2.50f ? " [USB]" : "");

    // Decrement first so cyclesUntilNextPoll == N means exactly N wake intervals until next poll
    if (bootCount > 0 && cyclesUntilNextPoll > 0) {
        cyclesUntilNextPoll--;
    }
    bool needsNetwork = (bootCount == 0 || cyclesUntilNextPoll <= 0 || cachedPayload[0] == '\0');
    bool networkSuccess = false;

    if (needsNetwork) {
        NetworkResult net = fetchDepartures(vBat, pBat);
        networkSuccess = net.success;
        telem.wifiMs += net.wifiTotalMs;
        telem.httpMs += net.httpMs;
        if (networkSuccess) {
            telem.polls++;
        } else {
            telem.netFails++;
        }

        if (!networkSuccess && bootCount == 0) {
            Serial.println("Initial fetch failed, sleeping...");
            telem.wakes++;
            telem.awakeMs += (millis() - wakeStartMs);
            telem.sleepSec += POLL_FALLBACK_SLEEP_SECONDS;
            Serial.flush();
            esp_sleep_enable_timer_wakeup(POLL_FALLBACK_SLEEP_SECONDS * 1000000ULL);
            esp_deep_sleep_start();
        }
    }

    JsonDocument doc;
    if (deserializeJson(doc, cachedPayload) == DeserializationError::Ok) {
        if (needsNetwork && networkSuccess) {
            syncSystemTime(doc);
            int suggested = doc["suggested_sleep_seconds"] | (NETWORK_POLL_EVERY_N_CYCLES * 60);
            cyclesUntilNextPoll = max(1, (suggested + 30) / 60);
            Serial.printf("Network sync ok, next poll in %d cycles\n", cyclesUntilNextPoll);
        } else if (needsNetwork && !networkSuccess) {
            cyclesUntilNextPoll = 1;
            Serial.println("Network failed, retrying next cycle");
        }

        setenv("TZ", "CET-1CEST,M3.5.0,M10.5.0/3", 1);
        tzset();

        time_t now = time(NULL);
        DisplaySnapshot curSnapshot = buildSnapshot(doc, now, vBat, pBat);

        bool doFullRefresh = (bootCount == 0 || !prevSnapshot.valid || (bootCount % FULL_REFRESH_EVERY_N_CYCLES == 0));
        if (!doFullRefresh && memcmp(&curSnapshot, &prevSnapshot, sizeof(DisplaySnapshot)) == 0) {
            Serial.println("No display changes, skipping refresh");
            telem.epdSkip++;
        } else {
            uint32_t epdStart = millis();
            updateDisplay(curSnapshot, doFullRefresh);
            telem.epdMs += (millis() - epdStart);
            if (doFullRefresh || !prevSnapshot.valid) {
                telem.epdFull++;
            } else {
                telem.epdPart++;
            }
            prevSnapshot = curSnapshot;
        }
    } else {
        Serial.println("JSON parse failed");
        cachedPayload[0] = '\0';
        cyclesUntilNextPoll = 0;
    }

    bootCount++;
    telem.wakes++;
    telem.awakeMs += (millis() - wakeStartMs);
    telem.sleepSec += DISPLAY_REFRESH_SLEEP_SECONDS;
    Serial.printf("Sleeping for %d seconds (awake: %lu ms)...\n",
                  DISPLAY_REFRESH_SLEEP_SECONDS, (unsigned long)(millis() - wakeStartMs));
    Serial.flush();
    esp_sleep_enable_timer_wakeup(DISPLAY_REFRESH_SLEEP_SECONDS * 1000000ULL);
    esp_deep_sleep_start();
}

void loop() {
    // Never reached
}
