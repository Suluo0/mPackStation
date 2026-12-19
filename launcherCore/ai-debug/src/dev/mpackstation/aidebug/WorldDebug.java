package dev.mpackstation.aidebug;

import com.google.gson.JsonObject;
import com.mojang.serialization.JsonOps;
import net.minecraft.client.Minecraft;
import net.minecraft.client.gui.screens.inventory.AbstractContainerScreen;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.network.protocol.game.ServerboundSetCarriedItemPacket;
import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;
import net.minecraft.resources.ResourceLocation;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.tags.TagKey;
import net.minecraft.util.RandomSource;
import net.minecraft.world.InteractionHand;
import net.minecraft.world.inventory.ClickType;
import net.minecraft.world.item.ItemStack;
import net.minecraft.world.item.crafting.Recipe;
import net.minecraft.world.phys.BlockHitResult;
import net.minecraft.world.phys.Vec3;
import net.neoforged.neoforge.capabilities.Capabilities;
import net.neoforged.neoforge.items.IItemHandler;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.TimeUnit;
import java.util.function.Function;

final class WorldDebug {
    private WorldDebug() {}

    static Map<String, ?> dispatch(Minecraft client, String method, JsonObject arguments) throws Exception {
        if (client.getSingleplayerServer() == null || client.player == null || client.level == null) {
            throw new IllegalStateException("World tools require the selected local singleplayer session");
        }
        return switch (method) {
            case "ae2" -> Ae2Debug.dispatch(client, arguments);
            case "environment" -> environment(client, arguments);
            case "recipes" -> server(client, level -> recipes(level, arguments));
            case "item_probe" -> itemProbe(client, arguments);
            case "inspect_block" -> server(client, level -> inspect(level, position(arguments)));
            case "menu" -> menu(client, arguments);
            case "slot_click" -> slotClick(client, arguments);
            case "select_item" -> selectItem(client, arguments);
            case "interact_block" -> interact(client, arguments);
            case "close_menu" -> {
                if (client.screen instanceof AbstractContainerScreen<?> screen) {
                    screen.onClose();
                    yield Map.of("closed", true);
                }
                throw new IllegalStateException("No container screen is open");
            }
            case "player" -> Map.of("x", client.player.getX(), "y", client.player.getY(), "z", client.player.getZ());
            case "prepare_test_area" -> prepareTestArea(client);
            case "test_pose" -> testPose(client, arguments);
            default -> throw new IllegalArgumentException("Unknown world operation");
        };
    }

    private static <T> T server(Minecraft client, Function<ServerLevel, T> query) throws Exception {
        var server = client.getSingleplayerServer();
        var dimension = client.level.dimension();
        return server.submit(() -> {
            ServerLevel level = server.getLevel(dimension);
            if (level == null) {
                throw new IllegalStateException("The selected dimension is unavailable");
            }
            return query.apply(level);
        }).get(5, TimeUnit.SECONDS);
    }

    // The renderer resolves clock/compass predicates on the client thread.
    // Tag membership comes from the integrated server after data pack loading.
    private static Map<String, ?> itemProbe(Minecraft client, JsonObject args) throws Exception {
        ResourceLocation id = ResourceLocation.parse(args.get("item").getAsString());
        if (!BuiltInRegistries.ITEM.containsKey(id) || id.toString().equals("minecraft:air")) {
            throw new IllegalArgumentException("Choose a registered non-air item");
        }
        var stack = new ItemStack(BuiltInRegistries.ITEM.get(id));
        var model = client.getItemRenderer().getModel(stack, client.level, client.player, 0);
        var result = new LinkedHashMap<String, Object>();
        result.put("item", id.toString());
        result.put("dimension", client.level.dimension().location().toString());
        result.put("dayTime", client.level.getDayTime());
        result.put("customRenderer", model.isCustomRenderer());
        result.put("sprites", model.getQuads(null, null, RandomSource.create(42L))
                .stream().map(quad -> quad.getSprite().contents().name().toString()).distinct().limit(64).toList());
        if (args.has("tag")) {
            var tag = TagKey.create(Registries.ITEM, ResourceLocation.parse(args.get("tag").getAsString()));
            result.put("tag", server(client, level -> {
                var registry = level.registryAccess().registryOrThrow(Registries.ITEM);
                var holders = registry.getTag(tag);
                var members = holders.stream().flatMap(set -> set.stream())
                        .map(holder -> registry.getKey(holder.value()).toString()).sorted().toList();
                return Map.of("id", tag.location().toString(), "present", holders.isPresent(),
                        "contains", members.contains(id.toString()), "total", members.size(),
                        "members", members.subList(0, Math.min(256, members.size())));
            }));
        }
        return result;
    }

    private static Map<String, ?> recipes(ServerLevel level, JsonObject arguments) {
        ResourceLocation type = arguments.has("type") ? ResourceLocation.parse(arguments.get("type").getAsString()) : null;
        ResourceLocation output = arguments.has("output") ? ResourceLocation.parse(arguments.get("output").getAsString()) : null;
        if (type == null && output == null) {
            throw new IllegalArgumentException("Specify a recipe type or exact output item ID");
        }
        String match = arguments.has("match") ? arguments.get("match").getAsString() : "";
        int limit = arguments.has("limit") ? arguments.get("limit").getAsInt() : 20;
        if (limit < 1 || limit > 100) {
            throw new IllegalArgumentException("Recipe limit must be 1–100");
        }
        var ops = level.registryAccess().createSerializationContext(JsonOps.INSTANCE);
        var all = level.getServer().getRecipeManager().getRecipes().stream()
                .filter(holder -> type == null || type.equals(BuiltInRegistries.RECIPE_TYPE.getKey(holder.value().getType())))
                .filter(holder -> output == null || output.equals(BuiltInRegistries.ITEM.getKey(
                        holder.value().getResultItem(level.registryAccess()).getItem())))
                .filter(holder -> holder.id().toString().contains(match))
                .sorted(Comparator.comparing(holder -> holder.id().toString()))
                .toList();
        List<Map<String, ?>> rows = new ArrayList<>();
        for (var holder : all.stream().limit(limit).toList()) {
            var json = Recipe.CODEC.encodeStart(ops, holder.value());
            if (json.result().isPresent()) {
                var row = new LinkedHashMap<String, Object>();
                row.put("id", holder.id().toString());
                row.put("recipe", json.result().orElseThrow());
                ItemStack preview = holder.value().getResultItem(level.registryAccess());
                if (!preview.isEmpty()) {
                    row.put("preview", stack(preview));
                }
                rows.add(row);
            } else {
                rows.add(Map.of("id", holder.id().toString(), "codecError", json.error().orElseThrow().message()));
            }
        }
        return Map.of("source", "integrated-server-recipe-manager", "total", all.size(), "recipes", rows);
    }

    private static Map<String, ?> inspect(ServerLevel level, BlockPos pos) {
        if (!level.hasChunkAt(pos)) {
            throw new IllegalArgumentException("The target block is outside loaded chunks");
        }
        var state = level.getBlockState(pos);
        Map<String, Object> data = new LinkedHashMap<>();
        data.put("block", BuiltInRegistries.BLOCK.getKey(state.getBlock()).toString());
        data.put("state", state.toString());
        var entity = level.getBlockEntity(pos);
        if (entity != null) {
            data.put("entity", entity.getClass().getName());
            String nbt = entity.saveWithoutMetadata(level.registryAccess()).toString();
            data.put("stateNbt", nbt.substring(0, Math.min(nbt.length(), 24_000)));
        }
        var neighbors = new LinkedHashMap<String, Object>();
        for (Direction side : Direction.values()) {
            BlockPos neighbor = pos.relative(side);
            if (!level.hasChunkAt(neighbor)) {
                continue;
            }
            var neighborState = level.getBlockState(neighbor);
            Map<String, Object> connection = new LinkedHashMap<>();
            connection.put("block", BuiltInRegistries.BLOCK.getKey(neighborState.getBlock()).toString());
            connection.put("targetItems", inventory(Capabilities.ItemHandler.BLOCK.getCapability(level, pos, state, entity, side)));
            connection.put("neighborItems", inventory(Capabilities.ItemHandler.BLOCK.getCapability(level, neighbor, neighborState, level.getBlockEntity(neighbor), side.getOpposite())));
            var targetEnergy = Capabilities.EnergyStorage.BLOCK.getCapability(level, pos, state, entity, side);
            if (targetEnergy != null) {
                connection.put("targetEnergy", Map.of("stored", targetEnergy.getEnergyStored(),
                        "capacity", targetEnergy.getMaxEnergyStored(), "receive", targetEnergy.canReceive(),
                        "extract", targetEnergy.canExtract()));
            }
            var peer = Capabilities.EnergyStorage.BLOCK.getCapability(level, neighbor, neighborState, level.getBlockEntity(neighbor), side.getOpposite());
            if (peer != null) {
                connection.put("neighborEnergy", Map.of("stored", peer.getEnergyStored(),
                        "capacity", peer.getMaxEnergyStored(), "receive", peer.canReceive(), "extract", peer.canExtract()));
            }
            neighbors.put(side.getName(), connection);
        }
        data.put("neighbors", neighbors);
        data.put("position", List.of(pos.getX(), pos.getY(), pos.getZ()));
        return data;
    }

    private static Map<String, ?> inventory(IItemHandler handler) {
        if (handler == null) {
            return Map.of("available", false);
        }
        List<Map<String, ?>> items = new ArrayList<>();
        for (int index = 0; index < Math.min(handler.getSlots(), 128); index++) {
            var item = handler.getStackInSlot(index);
            if (!item.isEmpty()) {
                items.add(Map.of("slot", index, "stack", stack(item)));
            }
        }
        return Map.of("available", true, "slots", handler.getSlots(), "items", items);
    }

    private static Map<String, ?> stack(ItemStack item) {
        return Map.of("id", BuiltInRegistries.ITEM.getKey(item.getItem()).toString(),
                "count", item.getCount(), "name", item.getHoverName().getString());
    }

    private static AbstractContainerScreen<?> screen(Minecraft client) {
        if (client.screen instanceof AbstractContainerScreen<?> menu) {
            return menu;
        }
        throw new IllegalStateException("No container screen is open");
    }

    private static Map<String, ?> menu(Minecraft client, JsonObject arguments) throws ReflectiveOperationException {
        var screen = screen(client);
        var menu = screen.getMenu();
        ItemStack probe = ItemStack.EMPTY;
        if (arguments.has("item")) {
            var item = ResourceLocation.parse(arguments.get("item").getAsString());
            if (!BuiltInRegistries.ITEM.containsKey(item) || item.toString().equals("minecraft:air")) {
                throw new IllegalArgumentException("Choose a registered item for the slot acceptance query");
            }
            probe = new ItemStack(BuiltInRegistries.ITEM.get(item));
        }
        var left = AbstractContainerScreen.class.getDeclaredField("leftPos");
        var top = AbstractContainerScreen.class.getDeclaredField("topPos");
        left.setAccessible(true);
        top.setAccessible(true);
        int guiLeft = left.getInt(screen);
        int guiTop = top.getInt(screen);
        var slots = new ArrayList<Map<String, ?>>();
        for (int index = 0; index < menu.slots.size(); index++) {
            var slot = menu.getSlot(index);
            boolean playerSlot = slot.container == client.player.getInventory();
            var row = new LinkedHashMap<String, Object>(Map.of("slot", index, "x", guiLeft + slot.x, "y", guiTop + slot.y,
                    "owner", playerSlot ? "player" : "machine", "class", slot.getClass().getName(),
                    "active", slot.isActive(), "stack", stack(slot.getItem())));
            if (!playerSlot) {
                row.putAll(ModUi.slotState(slot));
                if (!probe.isEmpty()) {
                    row.put("acceptsItem", slot.isActive() && slot.mayPlace(probe));
                }
            }
            slots.add(row);
        }
        return Map.of("containerId", menu.containerId, "class", screen.getClass().getName(), "title",
                screen.getTitle().getString(), "slots", slots, "carried", stack(menu.getCarried()),
                "overlays", ModUi.visibleOverlays(screen));
    }

    private static Map<String, ?> slotClick(Minecraft client, JsonObject arguments) {
        var menu = screen(client).getMenu();
        int id = arguments.get("containerId").getAsInt();
        int index = arguments.get("slot").getAsInt();
        if (id != menu.containerId || index < 0 || index >= menu.slots.size() || !menu.getSlot(index).isActive()) {
            throw new IllegalArgumentException("The target slot is not active in the observed container");
        }
        boolean shift = arguments.has("shift") && arguments.get("shift").getAsBoolean();
        String button = arguments.has("button") ? arguments.get("button").getAsString() : "left";
        int mouseButton = switch (button) {
            case "left" -> 0;
            case "right" -> 1;
            default -> throw new IllegalArgumentException("Unsupported slot click button");
        };
        client.gameMode.handleInventoryMouseClick(id, index, mouseButton, shift ? ClickType.QUICK_MOVE : ClickType.PICKUP, client.player);
        return Map.of("containerId", id, "slot", index, "carried", stack(menu.getCarried()));
    }

    private static Map<String, ?> selectItem(Minecraft client, JsonObject arguments) {
        requireWorldView(client);
        ResourceLocation id = ResourceLocation.parse(arguments.get("item").getAsString());
        var inv = client.player.getInventory();
        int found = -1;
        for (int index = 0; index < 36; index++) {
            if (id.equals(BuiltInRegistries.ITEM.getKey(inv.getItem(index).getItem()))) {
                found = index;
                break;
            }
        }
        if (found < 0) {
            throw new IllegalArgumentException("Item is not in the player's inventory");
        }
        int hotbar = found;
        if (found >= 9) {
            hotbar = inv.selected;
            var menu = client.player.inventoryMenu;
            for (int index = 0; index < menu.slots.size(); index++) {
                var slot = menu.getSlot(index);
                if (slot.container == inv && slot.getContainerSlot() == found) {
                    client.gameMode.handleInventoryMouseClick(menu.containerId, index, hotbar, ClickType.SWAP, client.player);
                    break;
                }
            }
        }
        inv.selected = hotbar;
        client.player.connection.send(new ServerboundSetCarriedItemPacket(hotbar));
        return Map.of("hotbarSlot", hotbar, "selected", stack(inv.getSelected()));
    }

    private static Map<String, ?> interact(Minecraft client, JsonObject arguments) {
        requireWorldView(client);
        BlockPos block = position(arguments);
        Direction side = Direction.valueOf(arguments.get("face").getAsString().toUpperCase(Locale.ROOT));
        Vec3 hit = Vec3.atCenterOf(block).add(side.getStepX() * 0.5, side.getStepY() * 0.5, side.getStepZ() * 0.5);
        if (client.player.getEyePosition().distanceToSqr(hit) > 25 || client.level.getBlockState(block).isAir()) {
            throw new IllegalArgumentException("Interaction target is air or out of reach");
        }
        boolean sneak = arguments.has("sneak") && arguments.get("sneak").getAsBoolean() && !client.player.isShiftKeyDown();
        var player = client.player;
        if (sneak) {
            player.setShiftKeyDown(true);
            player.connection.send(new ServerboundPlayerCommandPacket(player, ServerboundPlayerCommandPacket.Action.PRESS_SHIFT_KEY));
        }
        try {
            var result = client.gameMode.useItemOn(player, InteractionHand.MAIN_HAND, new BlockHitResult(hit, side, block, false));
            if (result.consumesAction()) {
                player.swing(InteractionHand.MAIN_HAND);
            }
            return Map.of("result", result.toString(), "hand", stack(player.getMainHandItem()));
        } finally {
            if (sneak) {
                player.setShiftKeyDown(false);
                player.connection.send(new ServerboundPlayerCommandPacket(player, ServerboundPlayerCommandPacket.Action.RELEASE_SHIFT_KEY));
            }
        }
    }

    private static BlockPos position(JsonObject args) {
        return new BlockPos(args.get("x").getAsInt(), args.get("y").getAsInt(), args.get("z").getAsInt());
    }

    private static void requireWorldView(Minecraft client) {
        if (client.screen != null || client.getOverlay() != null) {
            throw new IllegalStateException("Close the current screen before interacting with the world");
        }
    }

    private static void requireCommands(Minecraft client) {
        if (!client.player.hasPermissions(2)) {
            throw new IllegalStateException("This test fixture requires commands in the local singleplayer world");
        }
    }

    private static Map<String, ?> environment(Minecraft client, JsonObject args) {
        requireCommands(client);
        var applied = new LinkedHashMap<String, Object>();
        if (args.has("time")) {
            int time = args.get("time").getAsInt();
            if (time < 0 || time > 23999) {
                throw new IllegalArgumentException("Set the test time using a tick from 0 to 23999");
            }
            applied.put("time", time);
        }
        if (args.has("weather")) {
            String weather = args.get("weather").getAsString();
            if (!List.of("clear", "rain", "thunder").contains(weather)) {
                throw new IllegalArgumentException("Weather must be clear, rain, or thunder");
            }
            applied.put("weather", weather);
        }
        applied.forEach((type, value) -> client.player.connection.sendCommand(
                type.equals("time") ? "time set " + value : "weather " + value));
        return applied;
    }

    private static Map<String, ?> prepareTestArea(Minecraft client) {
        requireCommands(client);
        BlockPos origin = client.player.blockPosition();
        int x = origin.getX();
        int z = origin.getZ();
        int y = 200;
        client.player.connection.sendCommand("fill " + (x - 6) + " " + y + " " + (z - 6) + " "
                + (x + 6) + " " + y + " " + (z + 6) + " minecraft:smooth_stone replace minecraft:air");
        client.player.connection.sendCommand("tp @s " + (x + 0.5) + " " + (y + 1) + " " + (z - 3.5) + " 0 25");
        return Map.of("x", x, "floorY", y, "z", z, "radius", 6);
    }

    private static Map<String, ?> testPose(Minecraft client, JsonObject args) throws Exception {
        requireCommands(client);
        double x = args.get("x").getAsDouble();
        double y = args.get("y").getAsDouble();
        double z = args.get("z").getAsDouble();
        double yaw = args.get("yaw").getAsDouble();
        if (!Double.isFinite(x) || !Double.isFinite(y) || !Double.isFinite(z) || !Double.isFinite(yaw)
                || y < 201 || y > 207) {
            throw new IllegalArgumentException("Test poses must remain near the elevated test platform");
        }
        if (new Vec3(x, y, z).distanceToSqr(client.player.position()) > 100) {
            double horizontal = new Vec3(x, 0, z).distanceToSqr(new Vec3(client.player.getX(), 0, client.player.getZ()));
            BlockPos floor = BlockPos.containing(x, 200, z);
            if (y != 201 || horizontal > 1024 || !server(client, level ->
                    level.hasChunkAt(floor) && level.getBlockState(floor).is(net.minecraft.world.level.block.Blocks.SMOOTH_STONE))) {
                throw new IllegalArgumentException("Remote test poses must land on a nearby loaded test platform");
            }
        }
        client.player.connection.sendCommand("tp @s " + x + " " + y + " " + z + " " + yaw + " 25");
        return Map.of("requested", List.of(x, y, z, yaw));
    }
}
