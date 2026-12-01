export const SOURCE_TEMPLATES = {
  C: `#include <stdio.h>

int main(void) {
    //C
    return 0;
}`,
  'C++': `#include <iostream>

using namespace std;

int main() {
    //C++
    return 0;
}`,
  Java: `import java.io.*;
import java.util.*;

public class Main {
    public static void main(String[] args) throws Exception {
      //Java
    }
}`,
  Python: `#Python`,
}
