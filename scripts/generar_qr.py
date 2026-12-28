#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
Genera el QR oficial de aprovisionamiento Device Owner de WatcherMDM.

Produce dos ficheros:
  * provisioning_qr.json -> JSON con las extra oficiales de Android (dútil para auditar)
  * provisioning_qr.png  -> imagen lista para imprimir/compartir

El QR lo consume el asistente de aprovisionamiento de Android (Device Owner):
  - PROVISIONING_DEVICE_ADMIN_COMPONENT_NAME        -> admin receptor del agente
  - PROVISIONING_DEVICE_ADMIN_PACKAGE_DOWNLOAD_LOCATION -> APK público del backend
  - PROVISIONING_DEVICE_ADMIN_SIGNATURE_CHECKSUM    -> checksum base64url de la firma
  - PROVISIONING_ADMIN_EXTRAS_BUNDLE                -> serverUrl + enrollmentToken
      (AdminPolicyComplianceActivity lee exactamente esas dos claves)

Uso:
  python scripts/generar_qr.py \
      --server-url https://watcher-production-9060bc5b.up.railway.app \
      --enrollment-token <TOKEN_DE_LA_CONSOLA>

Dependencias:  pip install "qrcode[pil]"
"""

import argparse
import json
import os
import sys

DEFAULT_SERVER_URL = "https://watcher-production-9060bc5b.up.railway.app"
DEFAULT_COMPONENT = "com.tercia.watchermdm/.admin.MdmDeviceAdminReceiver"
DEFAULT_SIGNATURE_CHECKSUM = "ABWtElLjM3UrBhuN_LefhFzQjclc_yOrVyclA1y5iuI"
APK_PATH = "/public/watcher-latest.apk"


def build_qr_json(server_url: str, enrollment_token: str, apk_url: str = "",
                  component: str = DEFAULT_COMPONENT,
                  checksum: str = DEFAULT_SIGNATURE_CHECKSUM) -> dict:
    """Monta el documento JSON del QR de aprovisionamiento."""
    server_url = server_url.strip().rstrip("/")
    enrollment_token = enrollment_token.strip()
    if not server_url:
        raise ValueError("la URL del servidor no puede estar vacía")
    if not enrollment_token:
        raise ValueError(
            "falta el enrollment_token: genéralo en la consola "
            "(POST /api/v1/admin/enrollment-tokens) o pásalo por parámetro"
        )

    if not apk_url:
        apk_url = server_url + APK_PATH
    apk_url = apk_url.strip()

    return {
        "android.app.extra.PROVISIONING_DEVICE_ADMIN_COMPONENT_NAME": component,
        "android.app.extra.PROVISIONING_DEVICE_ADMIN_PACKAGE_DOWNLOAD_LOCATION": apk_url,
        "android.app.extra.PROVISIONING_DEVICE_ADMIN_SIGNATURE_CHECKSUM": checksum,
        "android.app.extra.PROVISIONING_ADMIN_EXTRAS_BUNDLE": {
            "serverUrl": server_url,
            "enrollmentToken": enrollment_token,
        },
    }


def render_png(doc: dict, out_png: str) -> None:
    try:
        import qrcode
    except ImportError:
        sys.exit(
            "Falta la librería 'qrcode' para generar la imagen PNG.\n"
            'Instálala con:  pip install "qrcode[pil]"'
        )

    qr = qrcode.QRCode(
        error_correction=qrcode.constants.ERROR_CORRECT_M,
        box_size=8,
        border=4,
    )
    qr.add_data(json.dumps(doc, ensure_ascii=False, separators=(",", ":")))
    qr.make(fit=True)
    img = qr.make_image(fill_color="black", back_color="white")
    img.save(out_png)


def parse_args(argv=None) -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description="Genera el JSON y el PNG del QR de aprovisionamiento Device Owner de WatcherMDM.",
        formatter_class=argparse.ArgumentDefaultsHelpFormatter,
    )
    p.add_argument(
        "--server-url",
        default=os.environ.get("WATCHER_SERVER_URL", DEFAULT_SERVER_URL),
        help="URL base del backend Watcher (va dentro del ADMIN_EXTRAS_BUNDLE como serverUrl)",
    )
    p.add_argument(
        "--enrollment-token",
        default=os.environ.get("WATCHER_ENROLLMENT_TOKEN", ""),
        help="Token de enrolamiento (POST /api/v1/admin/enrollment-tokens de la consola)",
    )
    p.add_argument(
        "--apk-url",
        default="",
        help="URL completa del APK; por defecto <server-url>%s" % APK_PATH,
    )
    p.add_argument(
        "--signature-checksum",
        default=os.environ.get("WATCHER_SIGNATURE_CHECKSUM", DEFAULT_SIGNATURE_CHECKSUM),
        help="PROVISIONING_DEVICE_ADMIN_SIGNATURE_CHECKSUM (firma del APK release)",
    )
    p.add_argument("--component", default=DEFAULT_COMPONENT,
                   help="PROVISIONING_DEVICE_ADMIN_COMPONENT_NAME")
    p.add_argument("--out-json", default="provisioning_qr.json",
                   help="Ruta del JSON generado")
    p.add_argument("--out-png", default="provisioning_qr.png",
                   help="Ruta de la imagen PNG generada")
    p.add_argument("--skip-png", action="store_true",
                   help="Solo genera el JSON (no hace falta 'qrcode[pil]')")
    p.add_argument("--quiet", action="store_true", help="No imprime el JSON por pantalla")
    return p.parse_args(argv)


def main(argv=None) -> int:
    args = parse_args(argv)
    try:
        doc = build_qr_json(
            server_url=args.server_url,
            enrollment_token=args.enrollment_token,
            apk_url=args.apk_url,
            component=args.component,
            checksum=args.signature_checksum,
        )
    except ValueError as exc:
        print("Error: %s" % exc, file=sys.stderr)
        return 2

    with open(args.out_json, "w", encoding="utf-8") as fh:
        json.dump(doc, fh, ensure_ascii=False, indent=2)
        fh.write("\n")

    if not args.skip_png:
        render_png(doc, args.out_png)

    if not args.quiet:
        print(json.dumps(doc, ensure_ascii=False, indent=2))

    print("\nJSON  -> %s" % os.path.abspath(args.out_json), file=sys.stderr)
    if not args.skip_png:
        print("QR    -> %s" % os.path.abspath(args.out_png), file=sys.stderr)
    print("APK   -> %s" % doc["android.app.extra.PROVISIONING_DEVICE_ADMIN_PACKAGE_DOWNLOAD_LOCATION"],
          file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
