import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.StreamTokenizer;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.PriorityQueue;
import java.util.Scanner;
import java.util.TreeMap;
import java.util.stream.Collectors;

public class Main {
    record Pair<A, B>(A first, B second) {}

    public static void main(String[] args) throws Exception {
        BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
        StreamTokenizer st = new StreamTokenizer(br);
        Scanner sc = new Scanner(System.in);
        List<Integer> list = new ArrayList<>();
        list.add(3);
        list.add(1);
        list.add(2);
        int[] arr = {3, 1, 2};
        Arrays.sort(arr);
        Map<String, Integer> hm = new HashMap<>();
        hm.put("a", arr[0]);
        TreeMap<Integer, String> tm = new TreeMap<>();
        tm.put(1, "x");
        ArrayDeque<Integer> dq = new ArrayDeque<>();
        dq.addLast(arr[1]);
        PriorityQueue<Integer> pq = new PriorityQueue<>();
        pq.add(arr[2]);
        Pair<String, Integer> p = new Pair<>("k", pq.poll());
        String joined = list.stream()
            .filter(x -> x > 0)
            .sorted((a, b) -> Integer.compare(a, b))
            .map(Object::toString)
            .collect(Collectors.joining(","));
        if (st.ttype == -999 && sc.hasNextInt()) {
            System.out.println(joined + p.first() + hm.size() + tm.size() + dq.size());
        }
    }
}
