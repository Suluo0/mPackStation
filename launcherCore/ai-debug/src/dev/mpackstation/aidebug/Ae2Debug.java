package dev.mpackstation.aidebug;

import com.google.gson.JsonObject;
import net.minecraft.client.Minecraft;
import net.minecraft.client.gui.screens.inventory.AbstractContainerScreen;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.network.chat.Component;
import net.minecraft.network.protocol.common.custom.CustomPacketPayload;
import net.minecraft.resources.ResourceLocation;
import net.minecraft.world.inventory.AbstractContainerMenu;
import net.minecraft.world.inventory.Slot;
import net.minecraft.world.item.ItemStack;
import net.neoforged.neoforge.network.PacketDistributor;

import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.TimeUnit;

/** Optional adapter for AE2's native menus and read-only grid API. */
final class Ae2Debug {
    private static final String PATTERN_MENU = "appeng.menu.me.items.PatternEncodingTermMenu";
    private static final String STORAGE_MENU = "appeng.menu.me.common.MEStorageMenu";
    private static final String AMOUNT_MENU = "appeng.menu.me.crafting.CraftAmountMenu";
    private static final String CONFIRM_MENU = "appeng.menu.me.crafting.CraftConfirmMenu";
    private static final String ITEM_KEY = "appeng.api.stacks.AEItemKey";
    private static final String ACTION = "appeng.helpers.InventoryAction";
    private static final Map<String, String> TERMINAL_ACTIONS = Map.of(
            "craft", "AUTO_CRAFT", "take", "SHIFT_CLICK", "pick", "PICKUP_OR_SET_DOWN",
            "deposit", "PICKUP_OR_SET_DOWN");

    private Ae2Debug() {}

    static Map<String, ?> dispatch(Minecraft client, JsonObject args) throws Exception {
        String operation = args.get("op").getAsString();
        if (operation.equals("grid")) {
            var server = client.getSingleplayerServer();
            var dimension = client.level.dimension();
            return server.submit(() -> {
                var level = server.getLevel(dimension);
                var position = new BlockPos(args.get("x").getAsInt(), args.get("y").getAsInt(), args.get("z").getAsInt());
                if (level == null || !level.hasChunkAt(position)) {
                    throw new IllegalArgumentException("Grid anchor is outside loaded chunks");
                }
                var entity = level.getBlockEntity(position);
                if (entity == null || !entity.getClass().getName().startsWith("appeng.")) {
                    throw new IllegalArgumentException("Grid anchor must be a placed AE2 block entity");
                }
                return grid(entity, args);
            }).get(5, TimeUnit.SECONDS);
        }
        if (!(client.screen instanceof AbstractContainerScreen<?> screen)
                || screen.getMenu() != client.player.containerMenu
                || !screen.getMenu().getClass().getName().startsWith("appeng.")) {
            throw new IllegalStateException("Open an AE2 container first");
        }
        var menu = screen.getMenu();
        switch (operation) {
            case "menu":
                return menuState(menu, args);
            case "pattern_mode":
                requireMenu(menu, PATTERN_MENU);
                invoke(menu, "setMode", constant(menu, "appeng.parts.encoding.EncodingMode", args.get("mode").getAsString()));
                break;
            case "pattern_clear":
                requireMenu(menu, PATTERN_MENU);
                invoke(menu, "clear");
                break;
            case "pattern_fill":
                requireMenu(menu, PATTERN_MENU);
                return fillPattern(menu, args);
            case "pattern_encode":
                requireMenu(menu, PATTERN_MENU);
                invoke(menu, "encode");
                break;
            case "terminal_entries":
                requireMenu(menu, STORAGE_MENU);
                return terminalEntries(menu, args);
            case "terminal_click":
                requireMenu(menu, STORAGE_MENU);
                return terminalClick(menu, args);
            case "craft_amount":
                requireMenu(menu, AMOUNT_MENU);
                invoke(menu, "confirm", count(args, Integer.MAX_VALUE), false, false);
                break;
            case "craft_start":
                requireMenu(menu, CONFIRM_MENU);
                invoke(menu, "startJob");
                break;
            default:
                throw new IllegalArgumentException("Unknown AE2 operation: " + operation);
        }
        return Map.of("sent", operation, "container", menu.containerId);
    }

    private static Map<String, ?> menuState(AbstractContainerMenu menu, JsonObject args) {
        var result = new LinkedHashMap<String, Object>();
        result.put("source", "ae2-client-menu");
        result.put("menu", menu.getClass().getSimpleName());
        result.put("container", menu.containerId);
        result.put("carried", describeStack(menu, menu.getCarried()));
        if (isType(menu, PATTERN_MENU)) {
            result.put("mode", invoke(menu, "getMode").toString().toLowerCase(Locale.ROOT));
        }
        if (isType(menu, AMOUNT_MENU)) {
            Object target = invoke(menu, "getWhatToCraft");
            if (target != null) {
                result.put("target", genericStack(target));
            }
        }
        if (isType(menu, CONFIRM_MENU)) {
            result.put("noCpu", invoke(menu, "hasNoCPU"));
            result.put("cpuBytes", invoke(menu, "getCpuAvailableBytes"));
            Object plan = invoke(menu, "getPlan");
            if (plan != null) {
                var entries = (List<?>) invoke(plan, "getEntries");
                List<Map<String, ?>> rows = new ArrayList<>();
                for (Object entry : entries.stream().limit(limit(args)).toList()) {
                    rows.add(Map.of("item", id(invoke(entry, "getWhat")), "missing", invoke(entry, "getMissingAmount"),
                            "stored", invoke(entry, "getStoredAmount"), "craft", invoke(entry, "getCraftAmount")));
                }
                result.put("plan", Map.of("bytes", invoke(plan, "getUsedBytes"), "simulation", invoke(plan, "isSimulation"),
                        "total", entries.size(), "entries", rows));
            }
            try {
                Object error = menu.getClass().getField("submitError").get(menu);
                if (error != null && invoke(error, "result") != null) {
                    result.put("submissionError", invoke(error, "result").toString());
                }
            } catch (ReflectiveOperationException e) {
                throw new IllegalStateException("AE2 confirmation error state unavailable", e);
            }
        }
        List<Map<String, ?>> slots = new ArrayList<>();
        for (Slot slot : menu.slots) {
            Object semantic = invoke(menu, "getSlotSemantic", slot);
            if (semantic == null || !slot.isActive()) {
                continue;
            }
            String role = (String) invoke(semantic, "id");
            if (!role.equals("CRAFTING_GRID") && (boolean) invoke(semantic, "playerSide")) {
                continue;
            }
            slots.add(Map.of("index", slot.index, "role", role, "stack", describeStack(menu, slot.getItem())));
        }
        result.put("slots", slots);
        return result;
    }

    private static Map<String, ?> fillPattern(AbstractContainerMenu menu, JsonObject args) throws ReflectiveOperationException {
        var changes = args.getAsJsonArray("slots");
        if (changes == null || changes.isEmpty() || changes.size() > 27) {
            throw new IllegalArgumentException("Provide 1–27 pattern slots");
        }
        Object action = constant(menu, ACTION, "SET_FILTER");
        var factory = type(menu, "appeng.core.network.serverbound.InventoryActionPacket")
                .getConstructor(type(menu, ACTION), int.class, ItemStack.class);
        List<CustomPacketPayload> packets = new ArrayList<>();
        for (var change : changes) {
            JsonObject entry = change.getAsJsonObject();
            String role = entry.get("role").getAsString();
            Slot[] slots = (Slot[]) invoke(menu, switch (role) {
                case "crafting" -> "getCraftingGridSlots";
                case "processing_input" -> "getProcessingInputSlots";
                case "processing_output" -> "getProcessingOutputSlots";
                default -> throw new IllegalArgumentException("Unsupported pattern slot role: " + role);
            });
            int index = entry.get("index").getAsInt();
            if (index < 0 || index >= slots.length || !slots[index].isActive()) {
                throw new IllegalArgumentException("Pattern slot is unavailable in the active mode: " + role + "/" + index);
            }
            var filter = itemStack(entry.get("item").getAsString());
            int amount = count(entry, role.equals("crafting") ? 1 : Integer.MAX_VALUE);
            if (!role.equals("crafting")) {
                Object key = invokeStatic(type(menu, ITEM_KEY), "of", filter);
                filter = (ItemStack) invokeStatic(type(menu, "appeng.api.stacks.GenericStack"), "wrapInItemStack", key, (long) amount);
            }
            packets.add((CustomPacketPayload) factory.newInstance(action, slots[index].index, filter));
        }
        for (var packet : packets) {
            PacketDistributor.sendToServer(packet);
        }
        return Map.of("sent", "pattern_fill", "slots", packets.size(), "container", menu.containerId);
    }

    private static Map<String, ?> terminalEntries(AbstractContainerMenu menu, JsonObject args) {
        String filter = args.has("item") ? args.get("item").getAsString() : "";
        List<Map<String, ?>> rows = new ArrayList<>();
        for (Object entry : entries(menu)) {
            String item = id(invoke(entry, "getWhat"));
            if (item.contains(filter)) {
                rows.add(Map.of("item", item, "serial", invoke(entry, "getSerial"), "stored", invoke(entry, "getStoredAmount"),
                        "requestable", invoke(entry, "getRequestableAmount"), "craftable", invoke(entry, "isCraftable")));
            }
        }
        rows.sort(Comparator.comparing(row -> (String) row.get("item")));
        return Map.of("source", "ae2-client-terminal", "total", rows.size(), "entries", rows.stream().limit(limit(args)).toList());
    }

    private static Map<String, ?> terminalClick(AbstractContainerMenu menu, JsonObject args) {
        String name = args.get("action").getAsString();
        String action = TERMINAL_ACTIONS.get(name);
        if (action == null) {
            throw new IllegalArgumentException("Terminal action must be craft, take, pick, or deposit");
        }
        if (name.equals("deposit")) {
            if (menu.getCarried().isEmpty()) {
                throw new IllegalStateException("Nothing is carried for deposit");
            }
            invoke(menu, "handleInteraction", -1L, constant(menu, ACTION, action));
            return Map.of("sent", name);
        }
        String item = args.get("item").getAsString();
        List<Object> matching = new ArrayList<>();
        for (Object entry : entries(menu)) {
            if (id(invoke(entry, "getWhat")).equals(item)
                    && (name.equals("craft") ? (boolean) invoke(entry, "isCraftable") : (long) invoke(entry, "getStoredAmount") > 0L)) {
                matching.add(entry);
            }
        }
        if (matching.size() != 1) {
            throw new IllegalStateException("Expected one matching terminal entry for " + name + " " + item + ", found " + matching.size());
        }
        long serial = (long) invoke(matching.getFirst(), "getSerial");
        invoke(menu, "handleInteraction", serial, constant(menu, ACTION, action));
        return Map.of("sent", name, "item", item, "serial", serial);
    }

    private static Iterable<?> entries(AbstractContainerMenu menu) {
        Object repo = invoke(menu, "getClientRepo");
        if (repo == null) {
            throw new IllegalStateException("AE2 terminal client inventory has not synchronized");
        }
        return (Iterable<?>) invoke(repo, "getAllEntries");
    }

    private static Map<String, ?> grid(Object entity, JsonObject args) {
        Direction face = args.has("face") ? Direction.byName(args.get("face").getAsString()) : Direction.UP;
        if (face == null) {
            throw new IllegalArgumentException("Unknown grid face");
        }
        Object node;
        if (isType(entity, "appeng.blockentity.grid.AENetworkedBlockEntity")) {
            node = invoke(invoke(entity, "getMainNode"), "getNode");
        } else {
            node = invoke(entity, "getGridNode", face);
        }
        if (node == null) {
            return Map.of("source", "ae2-server-grid", "connected", false);
        }
        Object grid = invoke(node, "getGrid");
        if (grid == null) {
            return Map.of("source", "ae2-server-grid", "connected", false);
        }
        Object power = invoke(grid, "getEnergyService");
        Object pathing = invoke(grid, "getPathingService");
        Object crafting = invoke(grid, "getCraftingService");
        var inventory = invoke(invoke(invoke(grid, "getStorageService"), "getInventory"), "getAvailableStacks");
        List<Map<String, ?>> items = new ArrayList<>();
        if (args.has("items")) {
            for (var entry : args.getAsJsonArray("items")) {
                if (items.size() >= limit(args)) {
                    break;
                }
                String name = entry.getAsString();
                Object key = invokeStatic(type(entity, ITEM_KEY), "of", itemStack(name));
                items.add(Map.of("item", name, "stored", invoke(inventory, "get", key),
                        "craftable", invoke(crafting, "isCraftable", key), "requested", invoke(crafting, "getRequestedAmount", key)));
            }
        }
        List<Map<String, ?>> cpus = new ArrayList<>();
        for (Object cpu : (Iterable<?>) invoke(crafting, "getCpus")) {
            var row = new LinkedHashMap<String, Object>();
            row.put("busy", invoke(cpu, "isBusy"));
            row.put("bytes", invoke(cpu, "getAvailableStorage"));
            row.put("coprocessors", invoke(cpu, "getCoProcessors"));
            if (invoke(cpu, "getName") instanceof Component name) {
                row.put("name", name.getString());
            }
            Object job = invoke(cpu, "getJobStatus");
            if (job != null) {
                row.put("job", Map.of("target", genericStack(invoke(job, "crafting")),
                        "total", invoke(job, "totalItems"), "progress", invoke(job, "progress")));
            }
            cpus.add(row);
        }
        @SuppressWarnings("unchecked")
        var connectedSides = (Set<Direction>) invoke(node, "getConnectedSides");
        return Map.of("source", "ae2-server-grid", "connected", true, "online", invoke(node, "isOnline"),
                "powered", invoke(power, "isNetworkPowered"), "controller", invoke(pathing, "getControllerState").toString(),
                "nodes", invoke(grid, "size"), "channels", invoke(pathing, "getUsedChannels"),
                "sides", connectedSides.stream().map(Direction::getName).sorted().toList(), "cpus", cpus, "items", items);
    }

    private static Map<String, ?> genericStack(Object stack) {
        return Map.of("item", id(invoke(stack, "what")), "count", invoke(stack, "amount"));
    }

    private static Map<String, ?> describeStack(Object anchor, ItemStack stack) {
        if (stack.isEmpty()) {
            return Map.of();
        }
        Object wrapped = invokeStatic(type(anchor, "appeng.api.stacks.GenericStack"), "unwrapItemStack", stack);
        return wrapped == null ? Map.of("item", BuiltInRegistries.ITEM.getKey(stack.getItem()).toString(), "count", stack.getCount())
                : genericStack(wrapped);
    }

    private static ItemStack itemStack(String item) {
        ResourceLocation id = ResourceLocation.parse(item);
        if (!BuiltInRegistries.ITEM.containsKey(id)) {
            throw new IllegalArgumentException("Unknown item: " + item);
        }
        var stack = new ItemStack(BuiltInRegistries.ITEM.get(id));
        if (stack.isEmpty()) {
            throw new IllegalArgumentException("An item is required: " + item);
        }
        return stack;
    }

    private static String id(Object key) {
        return invoke(key, "getId").toString();
    }

    private static int count(JsonObject args, int max) {
        int count = args.has("count") ? args.get("count").getAsInt() : 1;
        if (count < 1 || count > max) {
            throw new IllegalArgumentException("Count must be between 1 and " + max);
        }
        return count;
    }

    private static int limit(JsonObject args) {
        int limit = args.has("limit") ? args.get("limit").getAsInt() : 20;
        if (limit < 1 || limit > 100) {
            throw new IllegalArgumentException("AE2 result limit must be between 1 and 100");
        }
        return limit;
    }

    private static boolean isType(Object target, String name) {
        return type(target, name).isInstance(target);
    }

    private static void requireMenu(Object target, String name) {
        if (!isType(target, name)) {
            throw new IllegalStateException("AE2 operation does not apply to the open menu: " + target.getClass().getSimpleName());
        }
    }

    private static Class<?> type(Object anchor, String name) {
        try {
            return Class.forName(name, false, anchor.getClass().getClassLoader());
        } catch (ClassNotFoundException e) {
            throw new IllegalStateException("AE2 API unavailable: " + name, e);
        }
    }

    private static Object constant(Object anchor, String className, String name) {
        return invokeStatic(type(anchor, className), "valueOf", name.toUpperCase(Locale.ROOT));
    }

    private static Object invoke(Object target, String name, Object... args) {
        return call(target.getClass(), target, name, args);
    }

    private static Object invokeStatic(Class<?> owner, String name, Object... args) {
        return call(owner, null, name, args);
    }

    private static Object call(Class<?> owner, Object target, String name, Object[] args) {
        for (Method method : owner.getMethods()) {
            if (!method.getName().equals(name) || method.getParameterCount() != args.length) {
                continue;
            }
            Class<?>[] parameters = method.getParameterTypes();
            boolean matches = true;
            for (int i = 0; i < args.length; i++) {
                Class<?> parameter = parameters[i];
                if (!parameter.isInstance(args[i]) && !(parameter == int.class && args[i] instanceof Integer)
                        && !(parameter == long.class && args[i] instanceof Long)
                        && !(parameter == boolean.class && args[i] instanceof Boolean)) {
                    matches = false;
                    break;
                }
            }
            if (matches) {
                try {
                    if (!method.canAccess(target)) {
                        method.trySetAccessible();
                    }
                    return method.invoke(target, args);
                } catch (ReflectiveOperationException e) {
                    throw new IllegalStateException("AE2 call failed: " + name + " — " + e.getCause(), e);
                }
            }
        }
        throw new IllegalStateException("AE2 method unavailable: " + owner.getSimpleName() + "." + name);
    }
}
