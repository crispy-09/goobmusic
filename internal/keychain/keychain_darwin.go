//go:build darwin

package keychain

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>

static CFMutableDictionaryRef goobQuery(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef s = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef a = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s); CFRelease(a);
	return q;
}

static OSStatus goobSet(const char *service, const char *account, const void *data, int n) {
	CFMutableDictionaryRef q = goobQuery(service, account);
	CFDataRef d = CFDataCreate(NULL, data, n);
	CFMutableDictionaryRef upd = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(upd, kSecValueData, d);
	OSStatus st = SecItemUpdate(q, upd);
	if (st == errSecItemNotFound) {
		CFDictionarySetValue(q, kSecValueData, d);
		CFDictionarySetValue(q, kSecAttrAccessible, kSecAttrAccessibleAfterFirstUnlock);
		st = SecItemAdd(q, NULL);
	}
	CFRelease(upd); CFRelease(d); CFRelease(q);
	return st;
}

static OSStatus goobGet(const char *service, const char *account, void **out, int *n) {
	CFMutableDictionaryRef q = goobQuery(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef r = NULL;
	OSStatus st = SecItemCopyMatching(q, &r);
	CFRelease(q);
	if (st == errSecSuccess && r && CFGetTypeID(r) == CFDataGetTypeID()) {
		CFIndex len = CFDataGetLength((CFDataRef)r);
		*out = malloc(len > 0 ? len : 1);
		CFDataGetBytes((CFDataRef)r, CFRangeMake(0, len), *out);
		*n = (int)len;
	}
	if (r) CFRelease(r);
	return st;
}

static OSStatus goobDelete(const char *service, const char *account) {
	CFMutableDictionaryRef q = goobQuery(service, account);
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	return st;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

func status(st C.OSStatus) error {
	if st == C.errSecSuccess {
		return nil
	}
	if st == C.errSecItemNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("keychain error %d", int(st))
}

// Set stores data under account.
func Set(account string, data []byte) error {
	s, a := C.CString(Service), C.CString(account)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	var p unsafe.Pointer
	if len(data) > 0 {
		p = C.CBytes(data)
		defer C.free(p)
	}
	return status(C.goobSet(s, a, p, C.int(len(data))))
}

// Get reads what is stored under account.
func Get(account string) ([]byte, error) {
	s, a := C.CString(Service), C.CString(account)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	var out unsafe.Pointer
	var n C.int
	if err := status(C.goobGet(s, a, &out, &n)); err != nil {
		return nil, err
	}
	defer C.free(out)
	return C.GoBytes(out, n), nil
}

// Delete removes what is stored under account (nothing stored is fine).
func Delete(account string) error {
	s, a := C.CString(Service), C.CString(account)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	if err := status(C.goobDelete(s, a)); err != nil && err != ErrNotFound {
		return err
	}
	return nil
}
