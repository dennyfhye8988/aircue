// Adapted from iCTRL (Apache-2.0). See NOTICE.
#import "Phone.h"
#import <objc/message.h>
#import <objc/runtime.h>

#pragma clang diagnostic ignored "-Warc-performSelector-leaks"

extern void _XCTSetApplicationStateTimeout(NSTimeInterval timeout) __attribute__((weak_import));

static void skipIdle(id self, SEL _cmd, BOOL animations) {}
static void skipIdlePre(id self, SEL _cmd, BOOL animations, BOOL pre) {}

static id axClient(void) {
    id device = [NSClassFromString(@"XCUIDevice") performSelector:NSSelectorFromString(@"sharedDevice")];
    SEL s = NSSelectorFromString(@"accessibilityInterface");
    return [device respondsToSelector:s] ? [device performSelector:s] : nil;
}

static id text(id node, NSString *name) {
    SEL s = NSSelectorFromString(name);
    id v = [node respondsToSelector:s] ? [node performSelector:s] : nil;
    return [v isKindOfClass:NSString.class] ? v : @"";
}

// "end" is the index of the node's last descendant in out.
static void collect(id node, NSInteger depth, CGRect view, NSMutableArray *out) {
    if (!node || depth > 60 || out.count >= 1500) return;
    NSInteger type = 0;
    CGRect f = CGRectZero;
    SEL s = NSSelectorFromString(@"elementType");
    if ([node respondsToSelector:s]) type = (NSInteger)((NSUInteger(*)(id, SEL))objc_msgSend)(node, s);
    s = NSSelectorFromString(@"frame");
    if ([node respondsToSelector:s]) f = ((CGRect(*)(id, SEL))objc_msgSend)(node, s);
    NSMutableDictionary *entry = nil;
    if (f.size.width > 0 && f.size.height > 0 && CGRectContainsPoint(view, CGPointMake(CGRectGetMidX(f), CGRectGetMidY(f)))) {
        entry = [@{@"type": @(type), @"label": text(node, @"label"), @"value": text(node, @"value"),
                   @"x": @(f.origin.x), @"y": @(f.origin.y), @"w": @(f.size.width), @"h": @(f.size.height)} mutableCopy];
        [out addObject:entry];
    }
    s = NSSelectorFromString(@"children");
    NSArray *kids = [node respondsToSelector:s] ? [node performSelector:s] : nil;
    if ([kids isKindOfClass:NSArray.class])
        for (id k in kids) collect(k, depth + 1, view, out);
    entry[@"end"] = @(out.count - 1);
}

@implementation Phone

+ (void)load {
    // XCTest records the whole test as video by default. This test never ends.
    [NSUserDefaults.standardUserDefaults registerDefaults:@{@"DisableDiagnosticScreenRecordings": @YES, @"DisableDiagnosticScreenshots": @YES}];
    Class c = NSClassFromString(@"XCUIApplicationProcess");
    Method m = class_getInstanceMethod(c, NSSelectorFromString(@"waitForQuiescenceIncludingAnimationsIdle:"));
    if (m) method_setImplementation(m, (IMP)skipIdle);
    m = class_getInstanceMethod(c, NSSelectorFromString(@"waitForQuiescenceIncludingAnimationsIdle:isPreEvent:"));
    if (m) method_setImplementation(m, (IMP)skipIdlePre);
}

+ (NSString *)catching:(void (^)(void))block {
    @try { block(); return nil; } @catch (NSException *e) { return e.reason ?: e.name; }
}

+ (void)shortenWaits {
    if (_XCTSetApplicationStateTimeout != NULL) _XCTSetApplicationStateTimeout(2);
    [self catching:^{
        id client = axClient();
        SEL s = NSSelectorFromString(@"_setAXTimeout:error:");
        NSError *err = nil;
        if ([client respondsToSelector:s]) ((BOOL(*)(id, SEL, double, NSError **))objc_msgSend)(client, s, 5, &err);
    }];
}

static pid_t pidOf(id element) { return [[element valueForKey:@"processIdentifier"] intValue]; }

// Asking takes 0.2 s, so elementsOf: uses the answer that activeApps got.
static NSDictionary *lastActive;

static NSArray *active(void) {
    id apps = [axClient() performSelector:NSSelectorFromString(@"activeApplications")];
    return [apps isKindOfClass:NSArray.class] ? apps : @[];
}

+ (NSArray<NSNumber *> *)activeApps {
    NSMutableArray *out = [NSMutableArray array];
    [self catching:^{
        NSMutableDictionary *now = [NSMutableDictionary dictionary];
        for (id a in active()) { [out addObject:@(pidOf(a))]; now[@(pidOf(a))] = a; }
        lastActive = now;
    }];
    return out;
}

+ (pid_t)processOf:(NSString *)bundleID {
    __block pid_t pid = 0;
    [self catching:^{
        id app = [[XCUIApplication alloc] initWithBundleIdentifier:bundleID];
        SEL s = NSSelectorFromString(@"processID");
        if ([app respondsToSelector:s]) pid = ((pid_t(*)(id, SEL))objc_msgSend)(app, s);
    }];
    return pid;
}

+ (void)closeApp:(NSString *)bundleID {
    [self catching:^{ [[[XCUIApplication alloc] initWithBundleIdentifier:bundleID] terminate]; }];
}

+ (BOOL)openApp:(NSString *)bundleID {
    __block BOOL ok = NO;
    [self catching:^{
        id ws = [NSClassFromString(@"LSApplicationWorkspace") performSelector:NSSelectorFromString(@"defaultWorkspace")];
        SEL s = NSSelectorFromString(@"openApplicationWithBundleID:");
        if ([ws respondsToSelector:s]) ok = ((BOOL(*)(id, SEL, id))objc_msgSend)(ws, s, bundleID);
    }];
    return ok;
}

+ (NSArray<NSDictionary<NSString *, id> *> *)elementsOf:(pid_t)pid screen:(CGRect)screen {
    __block NSMutableArray *out = nil;
    [self catching:^{
        id element = lastActive[@(pid)];
        if (!element) for (id a in active()) if (pidOf(a) == pid) element = a;
        id client = axClient();
        SEL request = NSSelectorFromString(@"requestSnapshotForElement:attributes:parameters:error:");
        if (!element || ![client respondsToSelector:request]) return;
        id names = [XCUIElement.class performSelector:NSSelectorFromString(@"standardAttributeNames")];
        NSMutableArray *want = [NSMutableArray arrayWithArray:[names isKindOfClass:NSSet.class] ? [names allObjects] : names];
        for (NSString *k in @[@"Label", @"Value", @"Identifier", @"PlaceholderValue", @"Frame"]) {
            NSString *full = [@"XC_kAXXCAttribute" stringByAppendingString:k];
            if (![want containsObject:full]) [want addObject:full];
        }
        NSError *err = nil;
        // The app itself applies these limits, so a long list stays fast.
        NSDictionary *limits = @{@"maxDepth": @60, @"maxChildren": @200, @"maxArrayCount": @200};
        id result = ((id(*)(id, SEL, id, id, id, NSError **))objc_msgSend)(client, request, element, want, limits, &err);
        id root = result ? [result performSelector:NSSelectorFromString(@"rootElementSnapshot")] : nil;
        if (!root) return;
        out = [NSMutableArray array];
        collect(root, 0, screen, out);
    }];
    return out;
}
@end
