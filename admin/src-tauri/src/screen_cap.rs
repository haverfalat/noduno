use serde::Serialize;

#[derive(Serialize, Clone)]
pub struct MonitorInfo {
    pub index: usize,
    pub label: String,
    pub x: i32,
    pub y: i32,
    pub w: i32,
    pub h: i32,
    pub primary: bool,
}

#[cfg(target_os = "windows")]
mod win {
    use super::MonitorInfo;
    use std::ffi::c_void;
    use std::mem::size_of;
    use std::ptr;

    #[repr(C)]
    #[derive(Clone, Copy)]
    struct Rect {
        left: i32,
        top: i32,
        right: i32,
        bottom: i32,
    }

    #[repr(C)]
    struct MonitorInfoW {
        cb_size: u32,
        rc_monitor: Rect,
        rc_work: Rect,
        dw_flags: u32,
    }

    #[repr(C)]
    struct BitmapInfoHeader {
        bi_size: u32,
        bi_width: i32,
        bi_height: i32,
        bi_planes: u16,
        bi_bit_count: u16,
        bi_compression: u32,
        bi_size_image: u32,
        bi_x_pels_per_meter: i32,
        bi_y_pels_per_meter: i32,
        bi_clr_used: u32,
        bi_clr_important: u32,
    }

    #[repr(C)]
    struct BitmapInfo {
        bmi_header: BitmapInfoHeader,
        bmi_colors: [u32; 1],
    }

    #[link(name = "user32")]
    extern "system" {
        fn GetDC(hwnd: *mut c_void) -> *mut c_void;
        fn ReleaseDC(hwnd: *mut c_void, hdc: *mut c_void) -> i32;
        fn GetSystemMetrics(index: i32) -> i32;
        fn EnumDisplayMonitors(
            hdc: *mut c_void,
            lprc_clip: *const Rect,
            lpfn_enum: extern "system" fn(*mut c_void, *mut c_void, *mut Rect, isize) -> i32,
            dw_data: isize,
        ) -> i32;
        fn GetMonitorInfoW(hmonitor: *mut c_void, lpmi: *mut MonitorInfoW) -> i32;
    }

    #[link(name = "gdi32")]
    extern "system" {
        fn CreateCompatibleDC(hdc: *mut c_void) -> *mut c_void;
        fn DeleteDC(hdc: *mut c_void) -> i32;
        fn CreateDIBSection(
            hdc: *mut c_void,
            lpbmi: *const BitmapInfo,
            usage: u32,
            ppv_bits: *mut *mut c_void,
            h_section: *mut c_void,
            offset: u32,
        ) -> *mut c_void;
        fn SelectObject(hdc: *mut c_void, h: *mut c_void) -> *mut c_void;
        fn DeleteObject(ho: *mut c_void) -> i32;
        fn SetStretchBltMode(hdc: *mut c_void, mode: i32) -> i32;
        fn StretchBlt(
            hdc_dest: *mut c_void,
            x_dest: i32,
            y_dest: i32,
            w_dest: i32,
            h_dest: i32,
            hdc_src: *mut c_void,
            x_src: i32,
            y_src: i32,
            w_src: i32,
            h_src: i32,
            rop: u32,
        ) -> i32;
        fn BitBlt(
            hdc: *mut c_void,
            x: i32,
            y: i32,
            cx: i32,
            cy: i32,
            hdc_src: *mut c_void,
            x1: i32,
            y1: i32,
            rop: u32,
        ) -> i32;
        fn GdiFlush() -> i32;
    }

    const SRCCOPY: u32 = 0x00CC0020;
    const CAPTUREBLT: u32 = 0x40000000;
    const HALFTONE: i32 = 4;

    extern "system" fn mon_cb(
        hmon: *mut c_void,
        _hdc: *mut c_void,
        _rect: *mut Rect,
        data: isize,
    ) -> i32 {
        unsafe {
            let list = &mut *(data as *mut Vec<(Rect, bool)>);
            let mut mi = MonitorInfoW {
                cb_size: size_of::<MonitorInfoW>() as u32,
                rc_monitor: Rect { left: 0, top: 0, right: 0, bottom: 0 },
                rc_work: Rect { left: 0, top: 0, right: 0, bottom: 0 },
                dw_flags: 0,
            };
            if GetMonitorInfoW(hmon, &mut mi) != 0 {
                list.push((mi.rc_monitor, (mi.dw_flags & 1) != 0));
            }
        }
        1
    }

    pub fn list_monitors() -> Vec<MonitorInfo> {
        let mut raw: Vec<(Rect, bool)> = Vec::new();
        unsafe {
            EnumDisplayMonitors(ptr::null_mut(), ptr::null(), mon_cb, &mut raw as *mut _ as isize);
        }
        if raw.is_empty() {
            let (w, h) = unsafe { (GetSystemMetrics(0), GetSystemMetrics(1)) };
            return vec![MonitorInfo {
                index: 0,
                label: format!("Primary Display ({}x{})", w, h),
                x: 0,
                y: 0,
                w,
                h,
                primary: true,
            }];
        }
        raw.into_iter()
            .enumerate()
            .map(|(idx, (r, primary))| {
                let w = r.right - r.left;
                let h = r.bottom - r.top;
                let tag = if primary { " (Primary)" } else { "" };
                MonitorInfo {
                    index: idx,
                    label: format!("Display {}{} ({}x{})", idx + 1, tag, w, h),
                    x: r.left,
                    y: r.top,
                    w,
                    h,
                    primary,
                }
            })
            .collect()
    }

    pub fn capture_jpeg(monitor_idx: usize, max_width: u32, quality: u8) -> Result<Vec<u8>, String> {
        let mons = list_monitors();
        let mon = mons.get(monitor_idx).or_else(|| mons.first()).ok_or("No monitor found")?;
        if mon.w <= 0 || mon.h <= 0 {
            return Err("Invalid monitor dimensions".to_string());
        }
        let sw = mon.w;
        let sh = mon.h;
        let (dw, dh) = if max_width > 0 && (sw as u32) > max_width {
            let nh = ((sh as u64 * max_width as u64) / sw as u64).max(1) as i32;
            (max_width as i32, nh)
        } else {
            (sw, sh)
        };

        let mut rgb = vec![0u8; (dw as usize) * (dh as usize) * 3];
        unsafe {
            let hdc_screen = GetDC(ptr::null_mut());
            if hdc_screen.is_null() {
                return Err("GetDC failed".to_string());
            }
            let hdc_mem = CreateCompatibleDC(hdc_screen);
            if hdc_mem.is_null() {
                ReleaseDC(ptr::null_mut(), hdc_screen);
                return Err("CreateCompatibleDC failed".to_string());
            }
            let bmi = BitmapInfo {
                bmi_header: BitmapInfoHeader {
                    bi_size: size_of::<BitmapInfoHeader>() as u32,
                    bi_width: dw,
                    bi_height: -dh,
                    bi_planes: 1,
                    bi_bit_count: 32,
                    bi_compression: 0,
                    bi_size_image: 0,
                    bi_x_pels_per_meter: 0,
                    bi_y_pels_per_meter: 0,
                    bi_clr_used: 0,
                    bi_clr_important: 0,
                },
                bmi_colors: [0],
            };
            let mut bits: *mut c_void = ptr::null_mut();
            let hbmp = CreateDIBSection(hdc_screen, &bmi, 0, &mut bits, ptr::null_mut(), 0);
            if hbmp.is_null() || bits.is_null() {
                DeleteDC(hdc_mem);
                ReleaseDC(ptr::null_mut(), hdc_screen);
                return Err("CreateDIBSection failed".to_string());
            }
            let old = SelectObject(hdc_mem, hbmp);
            if dw == sw && dh == sh {
                BitBlt(hdc_mem, 0, 0, dw, dh, hdc_screen, mon.x, mon.y, SRCCOPY | CAPTUREBLT);
            } else {
                SetStretchBltMode(hdc_mem, HALFTONE);
                StretchBlt(hdc_mem, 0, 0, dw, dh, hdc_screen, mon.x, mon.y, sw, sh, SRCCOPY | CAPTUREBLT);
            }
            GdiFlush();
            SelectObject(hdc_mem, old);

            let bgra = std::slice::from_raw_parts(bits as *const u8, (dw as usize) * (dh as usize) * 4);
            for i in 0..((dw as usize) * (dh as usize)) {
                rgb[i * 3] = bgra[i * 4 + 2];
                rgb[i * 3 + 1] = bgra[i * 4 + 1];
                rgb[i * 3 + 2] = bgra[i * 4];
            }

            DeleteObject(hbmp);
            DeleteDC(hdc_mem);
            ReleaseDC(ptr::null_mut(), hdc_screen);
        }

        let mut out = Vec::with_capacity(8 + 64 * 1024);
        out.extend_from_slice(&(dw as u32).to_le_bytes());
        out.extend_from_slice(&(dh as u32).to_le_bytes());
        let enc = jpeg_encoder::Encoder::new(&mut out, quality.clamp(20, 98));
        enc.encode(&rgb, dw as u16, dh as u16, jpeg_encoder::ColorType::Rgb)
            .map_err(|e| e.to_string())?;
        Ok(out)
    }
}

#[cfg(not(target_os = "windows"))]
mod win {
    use super::MonitorInfo;
    pub fn list_monitors() -> Vec<MonitorInfo> {
        vec![]
    }
    pub fn capture_jpeg(_monitor_idx: usize, _max_width: u32, _quality: u8) -> Result<Vec<u8>, String> {
        Err("Native screen capture is only implemented on Windows".to_string())
    }
}

#[tauri::command]
pub fn list_monitors() -> Vec<MonitorInfo> {
    win::list_monitors()
}

#[tauri::command]
pub fn capture_monitor_jpeg(
    monitor_idx: usize,
    max_width: u32,
    quality: u8,
) -> Result<tauri::ipc::Response, String> {
    let bytes = win::capture_jpeg(monitor_idx, max_width, quality)?;
    Ok(tauri::ipc::Response::new(bytes))
}
