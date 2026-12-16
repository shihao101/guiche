---
name: mobile-app-static-review
description: Inspect user-supplied Android and iOS package metadata without executing an application.
domain: MOBILE_APP
capability: mobile.app_structure_review
version: 1.0.0
---

# Mobile Application Static Review

## Purpose
Index and inspect user-supplied APK or IPA package structures without executing the application.

## Required input
- User-uploaded APK/IPA Evidence.
- Registered capability: `mobile.app_structure_review`.

## Procedure
1. Verify archive Evidence hash and size.
2. Inspect archive entries and locate Android manifests/network security configuration, iOS Info.plist/entitlements, embedded provisioning profiles and `PrivacyInfo.xcprivacy` declarations. Summarize tracking, collected-data and accessed-API declaration counts without treating declarations as proof of runtime behavior.
3. Identify package metadata, declared permissions, URL schemes, transport security settings and bundled configuration files where readable.
4. Separate archive-name indicators from decoded semantic facts. Decode binary Android XML Manifest files within the archive metadata budget. Note binary or encrypted formats that this V1 static parser does not understand.
5. Record missing dynamic-analysis coverage explicitly.

## Output
- Package inventory and observed configuration markers.
- Candidate issues only when the supplied file provides sufficient evidence.
- Explicit limitations for binary manifests, obfuscated code and runtime behavior.

## Safety limits
No APK/IPA installation, emulator execution, device connection, dynamic instrumentation, certificate interception or application traffic generation.
